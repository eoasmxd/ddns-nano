package core

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
)

// UpdateStatus describes the outcome of a DNS record upsert operation.
// UpdateStatus 描述单次 DNS 记录更新操作的结果状态。
type UpdateStatus string

const (
	StatusUnchanged UpdateStatus = "unchanged"
	StatusCreated   UpdateStatus = "created"
	StatusUpdated   UpdateStatus = "updated"
	StatusDryRun    UpdateStatus = "dry-run"
)

// DNSProvider defines the callback interface required by the DDNS core to upsert A/AAAA records.
// DNSProvider 定义内核对外部 DNS 驱动的 A/AAAA 记录幂等更新契约。
type DNSProvider interface {
	// UpsertRecord ensures the given FQDN has a single record of recordType pointing to ip.
	// UpsertRecord 确保指定 FQDN 的 recordType 记录指向目标 ip。
	UpsertRecord(fqdn, recordType, ip string) (UpdateStatus, error)
}

// Config holds all parameters required to run DDNS synchronization.
// Config 定义 DDNS 同步所需的全部参数。
type Config struct {
	Domains  []string
	IPv4URL  string
	IPv6URL  string
	Interval time.Duration
	Provider DNSProvider
}

type stackTask struct {
	family     string
	recordType string
	probeURL   string
	wantV6     bool
}

func parseConfig(cfg Config) ([]string, []stackTask, error) {
	if cfg.Interval < 0 {
		return nil, nil, fmt.Errorf("interval must not be negative: %s", cfg.Interval)
	}
	var domains []string
	for _, raw := range cfg.Domains {
		trimmed := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if trimmed != "" && !slices.Contains(domains, trimmed) {
			domains = append(domains, trimmed)
		}
	}
	if len(domains) == 0 {
		return nil, nil, fmt.Errorf("domain list must not be empty")
	}

	var tasks []stackTask
	if rawV4 := strings.TrimSpace(cfg.IPv4URL); rawV4 != "" {
		cleanV4, err := parseProbeURL(rawV4)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid -4 URL: %w", err)
		}
		tasks = append(tasks, stackTask{
			family:     "IPv4",
			recordType: "A",
			probeURL:   cleanV4,
			wantV6:     false,
		})
	}
	if rawV6 := strings.TrimSpace(cfg.IPv6URL); rawV6 != "" {
		cleanV6, err := parseProbeURL(rawV6)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid -6 URL: %w", err)
		}
		tasks = append(tasks, stackTask{
			family:     "IPv6",
			recordType: "AAAA",
			probeURL:   cleanV6,
			wantV6:     true,
		})
	}
	if len(tasks) == 0 {
		return nil, nil, fmt.Errorf("at least one of -4 <url> or -6 <url> must be specified")
	}
	return domains, tasks, nil
}

// EqualIP compares two IP strings semantically, falling back to case-insensitive string equality.
// EqualIP 按语义规范比较两个 IP 字符串，解析失败时退回忽略大小写的文本比较。
func EqualIP(a, b string) bool {
	addrA, errA := netip.ParseAddr(strings.TrimSpace(a))
	addrB, errB := netip.ParseAddr(strings.TrimSpace(b))
	if errA == nil && errB == nil {
		return addrA == addrB
	}
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// SplitSubDomain normalizes fqdn and zone and returns the zone plus relative host label (apexValue for apex).
// SplitSubDomain 规范化域名与区域，返回主域名及相对主机记录名（根域名返回 apexValue）。
func SplitSubDomain(fqdn, zone, apexValue string) (cleanZone, sub string, err error) {
	cleanZone = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone), "."))
	cleanFQDN := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	if cleanZone == "" || cleanFQDN == "" {
		return "", "", fmt.Errorf("zone and fqdn must not be empty")
	}
	if cleanFQDN == cleanZone {
		return cleanZone, apexValue, nil
	}
	if prefix, ok := strings.CutSuffix(cleanFQDN, "."+cleanZone); ok && prefix != "" {
		return cleanZone, prefix, nil
	}
	return "", "", fmt.Errorf("domain %s does not belong to zone %s", cleanFQDN, cleanZone)
}

// Run parses standard command-line flags and executes DDNS synchronization using provider.
// Run 解析标准命令行参数并使用指定 DNSProvider 执行 DDNS 同步。
func Run(provider DNSProvider) {
	RunWithFactory(func() (DNSProvider, error) {
		return provider, nil
	})
}

// RunWithFactory parses and validates CLI flags before constructing the provider so -v/-h and invalid args fail fast without credentials.
// RunWithFactory 先解析并校验命令行参数再构造 DNSProvider，确保 -v/-h 及非法入参无需环境变量即可快速返回。
func RunWithFactory(factory func() (DNSProvider, error)) {
	domainsFlag := flag.String("d", "", "Comma-separated list of domains (e.g. example.com,home.example.com)")
	ipv4URL := flag.String("4", "", "IPv4 public IP probe HTTPS URL (enables A record update)")
	ipv6URL := flag.String("6", "", "IPv6 public IP probe HTTPS URL (enables AAAA record update)")
	interval := flag.Duration("i", 5*time.Minute, "Polling interval (e.g. 5m, 30s; 0 for one-shot)")
	showVersion := flag.Bool("v", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(Version())
		return
	}
	if flag.NArg() > 0 {
		LogError("Invalid arguments: unexpected positional arguments: %s", strings.Join(flag.Args(), " "))
		os.Exit(1)
	}

	cfg := Config{
		Domains:  strings.Split(*domainsFlag, ","),
		IPv4URL:  *ipv4URL,
		IPv6URL:  *ipv6URL,
		Interval: *interval,
	}
	if _, _, err := parseConfig(cfg); err != nil {
		LogError("Invalid arguments: %v", err)
		os.Exit(1)
	}

	provider, err := factory()
	if err != nil {
		LogError("%v", err)
		os.Exit(1)
	}
	cfg.Provider = provider

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := RunLoop(ctx, cfg); err != nil {
		LogError("Sync failed: %v", err)
		os.Exit(1)
	}
}

func syncPass(ctx context.Context, provider DNSProvider, domains []string, tasks []stackTask, cache map[string]string) error {
	var errs []error
	for _, task := range tasks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ip, err := detectPublicIP(ctx, task.probeURL, task.wantV6)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			LogError("%s detection failed: %v", task.family, err)
			errs = append(errs, fmt.Errorf("%s detection failed: %w", task.family, err))
			continue
		}
		var prevIP string
		if cache != nil {
			if cachedIP, ok := cache[task.family]; ok {
				if EqualIP(cachedIP, ip) {
					continue
				}
				prevIP = cachedIP
			}
		}
		if prevIP != "" {
			LogInfo("Public %s address changed: %s -> %s", task.family, prevIP, ip)
		} else {
			LogInfo("Detected public %s address: %s", task.family, ip)
		}

		stackOK := true
		for _, domain := range domains {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			status, err := provider.UpsertRecord(domain, task.recordType, ip)
			if err != nil {
				stackOK = false
				LogError("Failed to upsert %s %s -> %s: %v", task.recordType, domain, ip, err)
				errs = append(errs, fmt.Errorf("%s %s: %w", task.recordType, domain, err))
				continue
			}
			switch status {
			case StatusUnchanged:
				LogInfo("%s %s is already up to date (%s).", task.recordType, domain, ip)
			case StatusCreated:
				LogInfo("Created %s %s -> %s.", task.recordType, domain, ip)
			case StatusUpdated:
				LogInfo("Updated %s %s -> %s.", task.recordType, domain, ip)
			}
		}
		if cache != nil && stackOK {
			cache[task.family] = ip
		}
	}
	return errors.Join(errs...)
}

// Sync detects enabled public IP addresses and upserts target DNS records once.
// Sync 探测已启用协议栈的公网 IP 并对目标域名执行单次幂等更新。
func Sync(cfg Config) error {
	if cfg.Provider == nil {
		return fmt.Errorf("DNSProvider must not be nil")
	}
	domains, tasks, err := parseConfig(cfg)
	if err != nil {
		return err
	}
	return syncPass(context.Background(), cfg.Provider, domains, tasks, nil)
}

// RunLoop executes DDNS sync once when cfg.Interval == 0, or periodically with an in-memory per-stack IP cache when cfg.Interval > 0.
// RunLoop 在 cfg.Interval == 0 时执行单次同步；大于 0 时按周期循环探测，并按协议栈在内存中缓存已同步的 IP。
func RunLoop(ctx context.Context, cfg Config) error {
	if cfg.Provider == nil {
		return fmt.Errorf("DNSProvider must not be nil")
	}
	domains, tasks, err := parseConfig(cfg)
	if err != nil {
		return err
	}
	if cfg.Interval == 0 {
		return syncPass(ctx, cfg.Provider, domains, tasks, nil)
	}

	LogInfo("Starting DDNS loop (interval: %s).", cfg.Interval)
	cache := make(map[string]string, len(tasks))
	for {
		_ = syncPass(ctx, cfg.Provider, domains, tasks, cache)
		if ctx.Err() != nil {
			LogInfo("Received stop signal, exiting.")
			return nil
		}
		timer := time.NewTimer(cfg.Interval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			LogInfo("Received stop signal, exiting.")
			return nil
		case <-timer.C:
		}
	}
}

// LogInfo writes a timestamped, prefixed informational message to stdout.
// LogInfo 向标准输出打印带本地时间戳与统一前缀的普通日志。
func LogInfo(format string, args ...any) {
	msg := strings.TrimRight(fmt.Sprintf(format, args...), "\r\n")
	fmt.Fprintf(os.Stdout, "%s [ddns-nano] %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

// LogError writes a timestamped, prefixed error or warning message to stderr.
// LogError 向标准错误输出打印带本地时间戳与统一前缀的错误或警告日志。
func LogError(format string, args ...any) {
	msg := strings.TrimRight(fmt.Sprintf(format, args...), "\r\n")
	fmt.Fprintf(os.Stderr, "%s [ddns-nano] %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

