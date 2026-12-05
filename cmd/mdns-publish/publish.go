package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

const (
	recordTTL     = 120
	classHighBit  = 1 << 15
	probeInterval = 250 * time.Millisecond
)

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

func publish(ctx context.Context, host string, ip net.IP, ifaceName string, noReverse, verbose bool) error {
	records, err := addressRecords(host, ip, noReverse)
	if err != nil {
		return err
	}
	iface, networks, err := selectInterface(ifaceName, ip)
	if err != nil {
		return err
	}
	listen := net.ListenConfig{Control: reuseSocket}
	raw, err := listen.ListenPacket(ctx, "udp4", ":5353")
	if err != nil {
		return fmt.Errorf("监听 UDP 5353: %w", err)
	}
	defer raw.Close()
	conn := ipv4.NewPacketConn(raw)
	if err := conn.JoinGroup(iface, group); err != nil {
		return fmt.Errorf("网卡 %s 加入 mDNS 组播: %w", iface.Name, err)
	}
	if err := conn.SetMulticastInterface(iface); err != nil {
		return err
	}
	if err := conn.SetMulticastTTL(255); err != nil {
		return err
	}
	if err := conn.SetTTL(255); err != nil {
		return err
	}
	if err := conn.SetMulticastLoopback(true); err != nil {
		return err
	}
	// Older Windows versions may lack the interface ancillary data.
	_ = conn.SetControlMessage(ipv4.FlagInterface, true)
	fmt.Fprintf(os.Stderr, "%s · IPv4 mDNS %s\n", iface.Name, group)

	p := publisher{conn: conn, index: iface.Index, networks: networks, records: records, verbose: verbose}
	if err := p.run(ctx); ctx.Err() == nil {
		return err
	}
	return nil
}

type publisher struct {
	conn     *ipv4.PacketConn
	index    int
	networks []*net.IPNet
	records  []dnsmessage.Resource
	verbose  bool
}

func (p *publisher) send(msg dnsmessage.Message, to *net.UDPAddr) error {
	wire, err := msg.Pack()
	if err != nil {
		return err
	}
	if _, err := p.conn.WriteTo(wire, nil, to); err != nil {
		return fmt.Errorf("发送 mDNS 到 %s: %w", to, err)
	}
	return nil
}

func (p *publisher) announce(ttl uint32) error {
	msg := dnsmessage.Message{Header: dnsmessage.Header{Response: true, Authoritative: true}}
	for _, rr := range p.records {
		rr.Header.TTL = ttl
		rr.Header.Class |= classHighBit
		msg.Answers = append(msg.Answers, rr)
	}
	return p.send(msg, group)
}

func (p *publisher) run(ctx context.Context) error {
	probe := dnsmessage.Message{Authorities: p.records}
	for _, rr := range p.records {
		probe.Questions = append(probe.Questions, dnsmessage.Question{
			Name: rr.Header.Name, Type: dnsmessage.TypeALL, Class: dnsmessage.ClassINET | classHighBit,
		})
	}
	buffer := make([]byte, 9000)
	if err := p.receiveUntil(ctx, time.Now().Add(time.Duration(rand.Intn(250))*time.Millisecond), buffer, false, false); err != nil {
		return err
	}
	for n := 0; n < 3; n++ {
		if err := p.send(probe, group); err != nil {
			return err
		}
		if err := p.receiveUntil(ctx, time.Now().Add(probeInterval), buffer, true, false); err != nil {
			return err
		}
	}
	if err := p.announce(recordTTL); err != nil {
		return err
	}
	fmt.Printf("Established under name '%s' (%s)\n", strings.TrimSuffix(p.records[0].Header.Name.String(), "."), net.IP(p.records[0].Body.(*dnsmessage.AResource).A[:]))
	defer func() {
		if ctx.Err() != nil {
			_ = p.announce(0)
		}
	}()
	next := time.Now().Add(time.Second)
	for {
		if err := p.receiveUntil(ctx, next, buffer, false, true); err != nil {
			return err
		}
		if err := p.announce(recordTTL); err != nil {
			return err
		}
		next = time.Now().Add(60 * time.Second)
	}
}

func (p *publisher) receiveUntil(ctx context.Context, until time.Time, buffer []byte, probing, established bool) error {
	for ctx.Err() == nil && time.Now().Before(until) {
		deadline := time.Now().Add(probeInterval)
		if until.Before(deadline) {
			deadline = until
		}
		if err := p.conn.SetReadDeadline(deadline); err != nil {
			return err
		}
		n, cm, addr, err := p.conn.ReadFrom(buffer)
		if err != nil {
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				continue
			}
			return err
		}
		from := addr.(*net.UDPAddr)
		if cm != nil && cm.IfIndex != 0 && cm.IfIndex != p.index || !p.onLink(from.IP) {
			continue
		}
		var query dnsmessage.Message
		if query.Unpack(buffer[:n]) != nil || query.OpCode != 0 || query.RCode != dnsmessage.RCodeSuccess {
			continue
		}
		if (probing || established) && from.Port == group.Port {
			if err := checkConflict(query, p.records, probing); err != nil {
				return err
			}
		}
		if !established || query.Response {
			continue
		}
		legacy := from.Port != group.Port
		multicast, unicast := replies(query, p.records, legacy)
		for _, answer := range []struct {
			msg dnsmessage.Message
			to  *net.UDPAddr
		}{{multicast, group}, {unicast, from}} {
			if len(answer.msg.Answers) == 0 {
				continue
			}
			if err := p.send(answer.msg, answer.to); err != nil {
				return err
			}
			if p.verbose {
				fmt.Fprintf(os.Stderr, "应答 %s → %s\n", from, answer.to)
			}
		}
	}
	return ctx.Err()
}

func (p *publisher) onLink(ip net.IP) bool {
	for _, network := range p.networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func replies(query dnsmessage.Message, records []dnsmessage.Resource, legacy bool) (multicast, unicast dnsmessage.Message) {
	multicast.Header = dnsmessage.Header{Response: true, Authoritative: true}
	unicast.Header = multicast.Header
	for _, rr := range records {
		var toMulticast, toUnicast bool
		for _, question := range query.Questions {
			if !strings.EqualFold(question.Name.String(), rr.Header.Name.String()) ||
				question.Type != rr.Header.Type && question.Type != dnsmessage.TypeALL {
				continue
			}
			class := question.Class &^ classHighBit
			if class != dnsmessage.ClassINET && class != dnsmessage.ClassANY {
				continue
			}
			if legacy || question.Class&classHighBit != 0 {
				toUnicast = true
			} else {
				toMulticast = true
			}
		}
		if legacy {
			if toUnicast {
				unicast.ID, unicast.Questions = query.ID, query.Questions
				rr.Header.TTL = 10
				unicast.Answers = append(unicast.Answers, rr)
			}
		} else if !knownAnswer(query.Answers, rr) {
			rr.Header.Class |= classHighBit
			if toMulticast {
				multicast.Answers = append(multicast.Answers, rr)
			} else if toUnicast {
				unicast.Answers = append(unicast.Answers, rr)
			}
		}
	}
	return multicast, unicast
}

func knownAnswer(answers []dnsmessage.Resource, record dnsmessage.Resource) bool {
	for _, rr := range answers {
		if sameRecord(rr, record) && rr.Header.TTL >= record.Header.TTL/2 && bytes.Equal(recordData(rr), recordData(record)) {
			return true
		}
	}
	return false
}

func checkConflict(msg dnsmessage.Message, records []dnsmessage.Resource, probing bool) error {
	var sections [][]dnsmessage.Resource
	if msg.Response {
		sections = [][]dnsmessage.Resource{msg.Answers, msg.Authorities, msg.Additionals}
	} else if probing {
		sections = [][]dnsmessage.Resource{msg.Authorities}
	}
	for _, section := range sections {
		for _, remote := range section {
			for _, local := range records {
				if remote.Header.TTL == 0 || !sameRecord(remote, local) {
					continue
				}
				comparison := bytes.Compare(recordData(local), recordData(remote))
				if msg.Response && comparison != 0 || !msg.Response && comparison < 0 {
					return fmt.Errorf("名称冲突: %s。请检查同一网段是否有其他发布器", local.Header.Name.String())
				}
			}
		}
	}
	return nil
}

func sameRecord(a, b dnsmessage.Resource) bool {
	return a.Header.Type == b.Header.Type && a.Header.Class&^classHighBit == b.Header.Class&^classHighBit &&
		strings.EqualFold(a.Header.Name.String(), b.Header.Name.String())
}

func recordData(rr dnsmessage.Resource) []byte {
	switch body := rr.Body.(type) {
	case *dnsmessage.AResource:
		return body.A[:]
	case *dnsmessage.PTRResource:
		var wire []byte
		for _, label := range strings.Split(strings.TrimSuffix(strings.ToLower(body.PTR.String()), "."), ".") {
			wire = append(wire, byte(len(label)))
			wire = append(wire, label...)
		}
		return append(wire, 0)
	default:
		return nil
	}
}
