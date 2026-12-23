package main

import "github.com/eoasmxd/ddns-nano/core"

// ManualProvider prints target DNS record updates without calling external provider APIs.
// ManualProvider 仅打印拟更新的 DNS 记录信息，不发起任何外部服务商 API 请求。
type ManualProvider struct{}

// UpsertRecord logs the detected record details and returns core.StatusDryRun.
// UpsertRecord 输出探测到的记录详情并返回 core.StatusDryRun。
func (m *ManualProvider) UpsertRecord(fqdn, recordType, ip string) (core.UpdateStatus, error) {
	core.LogInfo("[Manual DDNS] Target record:\n  FQDN : %s\n  Type : %s\n  Value: %s", fqdn, recordType, ip)
	return core.StatusDryRun, nil
}

func main() {
	core.Run(&ManualProvider{})
}

