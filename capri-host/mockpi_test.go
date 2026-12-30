package main

import (
	"bufio"
	"crypto/tls"
	"net"
	"testing"
)

func dialAsPi(t *testing.T, raw net.Conn) *mockPi {
	cert, fp, err := loadIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := tls.Client(raw, &tls.Config{Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true, NextProtos: []string{"capri/1"}, MinVersion: tls.VersionTLS13})
	if err := c.Handshake(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &mockPi{t: t, id: identity{cert, fp}, host: fingerprint(c.ConnectionState().PeerCertificates[0].Raw), c: &Conn{r: bufio.NewReader(c), w: c}}
}
