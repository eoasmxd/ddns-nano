# Build stage / 构建阶段
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS builder
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

WORKDIR /app
COPY go.mod ./
COPY core/ ./core/
COPY cmd/ ./cmd/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-manual ./cmd/manual && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-cf ./cmd/cloudflare && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-aliyun ./cmd/aliyun && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-dnspod ./cmd/dnspod && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-aws ./cmd/aws && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-gd ./cmd/gd && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-dgon ./cmd/dgon && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-gcloud ./cmd/gcloud && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-namecheap ./cmd/namecheap && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-azure ./cmd/azure && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-ovh ./cmd/ovh && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-hetznercloud ./cmd/hetznercloud && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-duckdns ./cmd/duckdns && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-porkbun ./cmd/porkbun && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-namesilo ./cmd/namesilo && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -ldflags "-s -w" -o /bin/ddns-vultr ./cmd/vultr

# Runtime stage / 运行阶段
FROM alpine:3.21
RUN apk --no-cache add ca-certificates tzdata
COPY --from=builder /bin/ddns-manual /usr/local/bin/ddns-manual
COPY --from=builder /bin/ddns-cf /usr/local/bin/ddns-cf
COPY --from=builder /bin/ddns-aliyun /usr/local/bin/ddns-aliyun
COPY --from=builder /bin/ddns-dnspod /usr/local/bin/ddns-dnspod
COPY --from=builder /bin/ddns-aws /usr/local/bin/ddns-aws
COPY --from=builder /bin/ddns-gd /usr/local/bin/ddns-gd
COPY --from=builder /bin/ddns-dgon /usr/local/bin/ddns-dgon
COPY --from=builder /bin/ddns-gcloud /usr/local/bin/ddns-gcloud
COPY --from=builder /bin/ddns-namecheap /usr/local/bin/ddns-namecheap
COPY --from=builder /bin/ddns-azure /usr/local/bin/ddns-azure
COPY --from=builder /bin/ddns-ovh /usr/local/bin/ddns-ovh
COPY --from=builder /bin/ddns-hetznercloud /usr/local/bin/ddns-hetznercloud
COPY --from=builder /bin/ddns-duckdns /usr/local/bin/ddns-duckdns
COPY --from=builder /bin/ddns-porkbun /usr/local/bin/ddns-porkbun
COPY --from=builder /bin/ddns-namesilo /usr/local/bin/ddns-namesilo
COPY --from=builder /bin/ddns-vultr /usr/local/bin/ddns-vultr
USER nobody

