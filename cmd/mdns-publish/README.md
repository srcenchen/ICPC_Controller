# mdns-publish

在机房服务端发布 .local 主机名，无需 Avahi 或 D-Bus。

```sh
./mdns-publish icpc-server.local 10.1.166.6
```

Windows 下运行 `mdns-publish.exe`。出现 `Established under name` 后保持程序运行。默认发布 IPv4 A 记录，并选用持有该地址的组播网卡。可在主机名前加 `-i 网卡名` 指定网卡、`-v` 查看应答或 `--reverse` 同时发布反向 PTR 记录。仍兼容 Avahi 的 `-a -R` 写法。

选手机所在链路必须允许 UDP 5353 组播。发布成功后可在选手机执行 `getent ahostsv4 icpc-server.local` 或 `avahi-resolve -4 -n icpc-server.local`。Windows 7 的客户端需要有 Bonjour 等 mDNS 解析支持。

在此目录执行 `go build .`。Windows 7 使用 Go 1.20.14，设置 `GOOS=windows` 和 `GOARCH=amd64` 或 `GOARCH=386` 交叉编译。
