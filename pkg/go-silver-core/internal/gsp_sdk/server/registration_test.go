package server

import (
	"encoding/json"
	"fmt"
	"go-silver-core/internal/gsp"
	"go-silver-core/internal/gsp_sdk/model"
	"go-silver-core/pkg/mempool"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestControlConnectionsDoNotBlockUploads(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "one"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = file.WriteString("test bytes"); err != nil {
		t.Fatal(err)
	}
	s := NewGspSession("127.0.0.1:0", mempool.NewMemPool(4<<20))
	if err = s.BeSendMain(file); err != nil {
		t.Fatal(err)
	}
	if err = s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	connect := func() net.Conn {
		c, err := net.Dial("tcp", s.lis.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(5 * time.Second))
		return c
	}
	codec := gsp.Codec{}
	for i := 0; i < 64; i++ {
		raw, _ := json.Marshal(model.PeerRegReq{Operate: "peerReg", UUID: fmt.Sprint(i), Port: "3210"})
		if err = codec.EncodeTo(connect(), gsp.TypeJSON, raw); err != nil {
			t.Fatal(err)
		}
	}
	until := time.Now().Add(5 * time.Second)
	for {
		s.mu.RLock()
		n := len(s.Peers)
		s.mu.RUnlock()
		if n == 65 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("only %d peers", n)
		}
		time.Sleep(time.Millisecond)
	}
	c := connect()
	raw, _ := json.Marshal(model.GetChunkReq{Operate: "getChunk", Index: 0})
	if err = codec.EncodeTo(c, gsp.TypeJSON, raw); err != nil {
		t.Fatal(err)
	}
	if _, err = codec.Decode(c, make([]byte, 512)); err != nil {
		t.Fatal(err)
	}
	packet, err := codec.Decode(c, make([]byte, 512))
	if err != nil || string(packet.Payload) != "test bytes" {
		t.Fatal(err)
	}
}
