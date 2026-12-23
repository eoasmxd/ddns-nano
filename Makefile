export PATH := $(GOPATH)/bin:$(PATH)

.PHONY: all build fmt clean ddns-manual ddns-cf ddns-aliyun ddns-dnspod ddns-aws ddns-gd ddns-dgon ddns-gcloud ddns-namecheap ddns-azure ddns-ovh ddns-hetznercloud ddns-duckdns ddns-porkbun ddns-namesilo ddns-vultr

all: fmt build

build: ddns-manual ddns-cf ddns-aliyun ddns-dnspod ddns-aws ddns-gd ddns-dgon ddns-gcloud ddns-namecheap ddns-azure ddns-ovh ddns-hetznercloud ddns-duckdns ddns-porkbun ddns-namesilo ddns-vultr

fmt:
	go fmt ./...

ddns-manual:
	go build -o bin/ddns-manual ./cmd/manual

ddns-cf:
	go build -o bin/ddns-cf ./cmd/cloudflare

ddns-aliyun:
	go build -o bin/ddns-aliyun ./cmd/aliyun

ddns-dnspod:
	go build -o bin/ddns-dnspod ./cmd/dnspod

ddns-aws:
	go build -o bin/ddns-aws ./cmd/aws

ddns-gd:
	go build -o bin/ddns-gd ./cmd/gd

ddns-dgon:
	go build -o bin/ddns-dgon ./cmd/dgon

ddns-gcloud:
	go build -o bin/ddns-gcloud ./cmd/gcloud

ddns-namecheap:
	go build -o bin/ddns-namecheap ./cmd/namecheap

ddns-azure:
	go build -o bin/ddns-azure ./cmd/azure

ddns-ovh:
	go build -o bin/ddns-ovh ./cmd/ovh

ddns-hetznercloud:
	go build -o bin/ddns-hetznercloud ./cmd/hetznercloud

ddns-duckdns:
	go build -o bin/ddns-duckdns ./cmd/duckdns

ddns-porkbun:
	go build -o bin/ddns-porkbun ./cmd/porkbun

ddns-namesilo:
	go build -o bin/ddns-namesilo ./cmd/namesilo

ddns-vultr:
	go build -o bin/ddns-vultr ./cmd/vultr

clean:
	rm -f ./bin/ddns-manual
	rm -f ./bin/ddns-cf
	rm -f ./bin/ddns-aliyun
	rm -f ./bin/ddns-dnspod
	rm -f ./bin/ddns-aws
	rm -f ./bin/ddns-gd
	rm -f ./bin/ddns-dgon
	rm -f ./bin/ddns-gcloud
	rm -f ./bin/ddns-namecheap
	rm -f ./bin/ddns-azure
	rm -f ./bin/ddns-ovh
	rm -f ./bin/ddns-hetznercloud
	rm -f ./bin/ddns-duckdns
	rm -f ./bin/ddns-porkbun
	rm -f ./bin/ddns-namesilo
	rm -f ./bin/ddns-vultr
	rm -f ./ddns-*_*
	rm -rf ./packages ./dist

