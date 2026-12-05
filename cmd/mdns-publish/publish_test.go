package main

import (
	"net"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestAddressPublicationAndQueries(t *testing.T) {
	records, err := addressRecords("icpc-server.local", net.ParseIP("10.1.166.6"), false)
	if err != nil || len(records) != 2 || records[1].Header.Name.String() != "6.166.1.10.in-addr.arpa." {
		t.Fatalf("records = %+v, %v", records, err)
	}
	noReverse, err := addressRecords("icpc-server.local", net.ParseIP("10.1.166.6"), true)
	if err != nil || len(noReverse) != 1 {
		t.Fatalf("-R records = %+v, %v", noReverse, err)
	}
	query := dnsmessage.Message{Header: dnsmessage.Header{ID: 73}, Questions: []dnsmessage.Question{
		{Name: dnsmessage.MustNewName("ICPC-Server.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
	}}
	m, u := replies(query, noReverse, false)
	if len(m.Answers) != 1 || len(u.Answers) != 0 || m.ID != 0 || m.Answers[0].Header.Class&classHighBit == 0 {
		t.Fatalf("multicast reply = %+v, %+v", m, u)
	}
	m, u = replies(query, noReverse, true)
	if len(m.Answers) != 0 || len(u.Answers) != 1 || u.ID != query.ID || len(u.Questions) != 1 ||
		u.Answers[0].Header.TTL != 10 || u.Answers[0].Header.Class&classHighBit != 0 {
		t.Fatalf("legacy reply = %+v, %+v", m, u)
	}
	query.Questions[0].Class |= classHighBit
	m, u = replies(query, noReverse, false)
	if len(m.Answers) != 0 || len(u.Answers) != 1 || u.ID != 0 {
		t.Fatalf("QU reply = %+v, %+v", m, u)
	}
	query.Answers = noReverse
	_, u = replies(query, noReverse, false)
	if len(u.Answers) != 0 {
		t.Fatalf("known answer was repeated: %+v", u)
	}
}

func TestNameConflictAndProbeTieBreak(t *testing.T) {
	local, err := addressRecords("icpc-server.local", net.IPv4(10, 1, 166, 6), true)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := addressRecords("icpc-server.local", net.IPv4(10, 1, 166, 7), true)
	if err != nil {
		t.Fatal(err)
	}
	answer := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Answers: remote}
	if checkConflict(answer, local, false) == nil {
		t.Fatal("different established A record not detected")
	}
	probe := dnsmessage.Message{Authorities: remote}
	if checkConflict(probe, local, true) == nil || checkConflict(dnsmessage.Message{Authorities: local}, remote, true) != nil {
		t.Fatal("simultaneous probes did not select the same winner")
	}
	remote[0].Header.TTL = 0
	if checkConflict(answer, local, false) != nil {
		t.Fatal("expired record was treated as a conflict")
	}
}
