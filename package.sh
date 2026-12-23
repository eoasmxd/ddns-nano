#!/usr/bin/env bash
set -euo pipefail

# Build local ddns-manual to read the version.
# 仅编译本地 ddns-manual 以获取版本号。
make ddns-manual || { echo "make error"; exit 1; }

ddns_version=$(./bin/ddns-manual -v)
echo "build version: $ddns_version"

# Cross-compile binaries for all target platforms.
# 交叉编译全平台二进制文件。
make -f ./Makefile.cross-compiles || { echo "make cross-compiles error"; exit 1; }

rm -rf ./packages
mkdir -p ./packages

os_all='linux windows'
arch_all='386 amd64 arm arm64'
bins='ddns-manual ddns-cf ddns-aliyun ddns-dnspod ddns-aws ddns-gd ddns-dgon ddns-gcloud ddns-namecheap ddns-azure ddns-ovh ddns-hetznercloud ddns-duckdns ddns-porkbun ddns-namesilo ddns-vultr'

for os in $os_all; do
    for arch in $arch_all; do
        pkg_dir_name="ddns-nano_${ddns_version}_${os}_${arch}"
        pkg_path="./packages/${pkg_dir_name}"

        ext=""
        if [ "x${os}" = x"windows" ]; then
            ext=".exe"
        fi

        missing=0
        for bin in $bins; do
            if [ ! -f "./${bin}_${os}_${arch}${ext}" ]; then
                missing=1
                break
            fi
        done
        if [ $missing -eq 1 ]; then
            continue
        fi

        mkdir -p "${pkg_path}"
        for bin in $bins; do
            mv "./${bin}_${os}_${arch}${ext}" "${pkg_path}/${bin}${ext}"
        done

        cp ./LICENSE ./README.md ./README.zh.md "${pkg_path}/"

        # Package release archive.
        # 打包压缩归档文件。
        if [ "x${os}" = x"windows" ]; then
            (cd ./packages && zip -rq "${pkg_dir_name}.zip" "${pkg_dir_name}")
        else
            (cd ./packages && tar -zcf "${pkg_dir_name}.tar.gz" "${pkg_dir_name}")
        fi
        rm -rf "${pkg_path}"
    done
done

