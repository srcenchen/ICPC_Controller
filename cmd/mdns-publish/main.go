package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/net/dns/dnsmessage"
)

func main() {
	var ifaceName string
	var reverse, noReverse, verbose bool
	flag.Bool("a", false, "兼容 Avahi 的地址发布参数")
	flag.Bool("address", false, "兼容 Avahi 的地址发布参数")
	flag.BoolVar(&noReverse, "R", false, "兼容 Avahi 的仅发布 A 记录参数")
	flag.BoolVar(&noReverse, "no-reverse", false, "兼容 Avahi 的仅发布 A 记录参数")
	flag.BoolVar(&reverse, "reverse", false, "同时发布反向 PTR 记录")
	flag.BoolVar(&verbose, "v", false, "显示网络接口和应答日志")
	flag.BoolVar(&verbose, "verbose", false, "显示网络接口和应答日志")
	flag.StringVar(&ifaceName, "i", "", "组播网卡名，默认选择绑定了发布地址的网卡")
	flag.StringVar(&ifaceName, "interface", "", "组播网卡名")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法: mdns-publish 主机名.local IPv4")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := publish(ctx, strings.ToLower(flag.Arg(0)), net.ParseIP(flag.Arg(1)), ifaceName, !reverse || noReverse, verbose); err != nil {
		fmt.Fprintln(os.Stderr, "mdns-publish:", err)
		os.Exit(1)
	}
}

func addressRecords(host string, ip net.IP, noReverse bool) ([]dnsmessage.Resource, error) {
	host = strings.TrimSuffix(host, ".")
	label := strings.TrimSuffix(host, ".local")
	if label == host || len(label) == 0 || len(label) > 63 ||
		strings.Trim(label, "-") != label || strings.IndexFunc(label, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
	}) != -1 {
		return nil, errors.New("主机名应为单个 ASCII 标签加 .local")
	}
	v4 := ip.To4()
	if v4 == nil || !ip.IsGlobalUnicast() && !ip.IsLinkLocalUnicast() {
		return nil, errors.New("请填写有效的单播 IPv4 地址")
	}
	name := dnsmessage.MustNewName(host + ".")
	var address [4]byte
	copy(address[:], v4)
	records := []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: recordTTL},
		Body:   &dnsmessage.AResource{A: address},
	}}
	if !noReverse {
		reverse := fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa.", address[3], address[2], address[1], address[0])
		records = append(records, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(reverse), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET, TTL: recordTTL},
			Body:   &dnsmessage.PTRResource{PTR: name},
		})
	}
	return records, nil
}

func selectInterface(name string, ip net.IP) (*net.Interface, []*net.IPNet, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, err
	}
	for _, iface := range interfaces {
		if name != "" && iface.Name != name {
			continue
		}
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		var networks []*net.IPNet
		match := false
		for _, addr := range addrs {
			if network, ok := addr.(*net.IPNet); ok && network.IP.To4() != nil {
				networks = append(networks, network)
				match = match || network.IP.Equal(ip)
			}
		}
		if len(networks) > 0 && (match || name != "") {
			return &iface, networks, nil
		}
	}
	if name != "" {
		return nil, nil, fmt.Errorf("网卡 %q 不存在、未启用组播或没有 IPv4", name)
	}
	return nil, nil, fmt.Errorf("没有启用组播的网卡持有 %s。用 -i 指定现场网卡", ip)
}
