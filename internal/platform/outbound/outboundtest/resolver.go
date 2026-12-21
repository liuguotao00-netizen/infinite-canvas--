// Package outboundtest provides socket-free DNS fixtures for outbound policy tests.
package outboundtest

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// PublicDNS maps only the supplied hostnames to a public A record. Other names
// return NXDOMAIN; AAAA queries return no records. No network socket is opened.
// It changes process-global state: callers and their parents must not use
// t.Parallel. Cleanup restores the previous resolver (including nested fixtures).
func PublicDNS(t *testing.T, hosts ...string) {
	t.Helper()
	DNS(t, [4]byte{1, 1, 1, 1}, hosts...)
}

// ScriptedDNS returns answers for host in sequence (last answer repeats) to simulate DNS rebinding.
func ScriptedDNS(t *testing.T, host string, answers ...[4]byte) {
	t.Helper()
	if len(answers) == 0 {
		t.Fatal("ScriptedDNS requires at least one answer")
	}
	target := strings.ToLower(strings.TrimSuffix(host, ".")) + "."
	var mu sync.Mutex
	index := 0
	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, resolverAddress string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			for {
				var size [2]byte
				if _, err := io.ReadFull(server, size[:]); err != nil {
					return
				}
				wire := make([]byte, binary.BigEndian.Uint16(size[:]))
				if _, err := io.ReadFull(server, wire); err != nil {
					return
				}
				var query dnsmessage.Message
				if query.Unpack(wire) != nil || len(query.Questions) != 1 {
					return
				}
				q := query.Questions[0]
				response := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, Authoritative: true, RecursionDesired: query.RecursionDesired, RecursionAvailable: true}, Questions: query.Questions}
				if strings.ToLower(q.Name.String()) != target {
					response.RCode = dnsmessage.RCodeNameError
				} else if q.Type == dnsmessage.TypeA && q.Class == dnsmessage.ClassINET {
					mu.Lock()
					answer := answers[index]
					if index < len(answers)-1 {
						index++
					}
					mu.Unlock()
					response.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 0}, Body: &dnsmessage.AResource{A: answer}}}
				}
				packed, err := response.Pack()
				if err != nil {
					return
				}
				binary.BigEndian.PutUint16(size[:], uint16(len(packed)))
				if _, err := server.Write(append(size[:], packed...)); err != nil {
					return
				}
			}
		}()
		return client, nil
	}}
	t.Cleanup(func() { net.DefaultResolver = previous })
}

// DNS maps supplied names to a chosen IPv4 address without opening sockets.
func DNS(t *testing.T, address [4]byte, hosts ...string) {
	t.Helper()
	records := make(map[string][][4]byte, len(hosts))
	for _, host := range hosts {
		records[strings.ToLower(strings.TrimSuffix(host, "."))] = [][4]byte{address}
	}
	MultiDNS(t, records)
}

// MultiDNS maps supplied names to multiple IPv4 addresses in configured order without opening sockets.
func MultiDNS(t *testing.T, records map[string][][4]byte) {
	t.Helper()
	allowed := make(map[string][][4]byte, len(records))
	for host, addresses := range records {
		allowed[strings.ToLower(strings.TrimSuffix(host, "."))+"."] = addresses
	}
	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, resolverAddress string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			for {
				var size [2]byte
				if _, err := io.ReadFull(server, size[:]); err != nil {
					return
				}
				wire := make([]byte, binary.BigEndian.Uint16(size[:]))
				if _, err := io.ReadFull(server, wire); err != nil {
					return
				}
				var query dnsmessage.Message
				if query.Unpack(wire) != nil || len(query.Questions) != 1 {
					return
				}
				q := query.Questions[0]
				response := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, Authoritative: true, RecursionDesired: query.RecursionDesired, RecursionAvailable: true}, Questions: query.Questions}
				addresses, ok := allowed[strings.ToLower(q.Name.String())]
				if !ok {
					response.RCode = dnsmessage.RCodeNameError
				} else if q.Type == dnsmessage.TypeA && q.Class == dnsmessage.ClassINET {
					for _, address := range addresses {
						response.Answers = append(response.Answers, dnsmessage.Resource{
							Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
							Body:   &dnsmessage.AResource{A: address},
						})
					}
				}
				answer, err := response.Pack()
				if err != nil {
					return
				}
				binary.BigEndian.PutUint16(size[:], uint16(len(answer)))
				if _, err := server.Write(append(size[:], answer...)); err != nil {
					return
				}
			}
		}()
		return client, nil
	}}
	t.Cleanup(func() { net.DefaultResolver = previous })
}
