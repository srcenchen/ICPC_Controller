package service

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ICPCRemoteControl/internal/biz"
	"ICPCRemoteControl/internal/model"
)

func TestNumberRegistrationCycle(t *testing.T) {
	f := testFederation(t)
	assign := biz.NewIDAssigner(f.devices)
	h := NewTCPHandler(f.hub, f.devices, nil, assign, nil, f.settings, nil, nil)
	settings := NewSettingsHandler(f.settings, f.hub)
	mode := func(v bool) {
		w := httptest.NewRecorder()
		settings.Numbering(w, httptest.NewRequest("PUT", "/api/settings/numbering", strings.NewReader(fmt.Sprintf(`{"manual":%t}`, v))))
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	for _, name := range []string{"one", "two"} {
		if _, _, _, err := assign.AssignIdentity("", name, nil); err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.db.Exec("UPDATE devices SET student_name='Alice' WHERE assigned_id=1; INSERT INTO device_events(assigned_id,event) VALUES(1,'online'); INSERT INTO snapshot_deliveries VALUES(1,'device','1','now'); INSERT INTO power_schedules(action,run_at,target_type,target_ids,created_at) VALUES('shutdown','future','list','[1,2]','now')")
	if err != nil {
		t.Fatal(err)
	}
	mode(true)
	type result struct {
		id   int
		show bool
		err  error
	}
	begin := func(key string) (net.Conn, chan result) {
		local, peer := net.Pipe()
		t.Cleanup(func() { peer.Close() })
		peer.SetDeadline(time.Now().Add(5 * time.Second))
		done := make(chan result, 1)
		go func() {
			defer local.Close()
			f.settings.numberMu.RLock()
			id, _, show, err := h.registerNumber(local, bufio.NewReader(local), model.RegisterRequest{IdentityKey: key, DesktopUI: true})
			f.settings.numberMu.RUnlock()
			done <- result{id, show, err}
		}()
		return peer, done
	}
	prompt := func(c net.Conn) model.RegisterResponse {
		var m model.RegisterResponse
		if err := json.NewDecoder(c).Decode(&m); err != nil || m.Type != "number_required" || m.AssignedID < 9000 || m.AssignedID > 9999 {
			t.Fatalf("prompt: %+v %v", m, err)
		}
		return m
	}
	send := func(c net.Conn, n int) {
		if err := json.NewEncoder(c).Encode(model.NumberRequest{Type: "number_request", Number: n}); err != nil {
			t.Fatal(err)
		}
	}
	first, done := begin("one")
	a := prompt(first)
	summaries, err := f.devices.GetAll()
	if err != nil || len(summaries) != 2 || !summaries[0].NumberPending || summaries[0].Hostname != fmt.Sprintf("test-%d", a.AssignedID) || a.HostnamePrefix != "test" {
		t.Fatalf("temporary ID not immediately visible: %+v %v", summaries, err)
	}
	second, done2 := begin("two")
	b := prompt(second)
	if a.AssignedID == b.AssignedID {
		t.Fatal("temporary numbers collided")
	}
	send(first, 2)
	if r := <-done; r.err != nil || !r.show || r.id != 2 {
		t.Fatalf("first %+v", r)
	}
	send(second, 2)
	if !strings.Contains(prompt(second).Error, "占用") {
		t.Fatal("did not detect collision")
	}
	send(second, 1)
	if r := <-done2; r.err != nil || !r.show || r.id != 1 {
		t.Fatalf("second %+v", r)
	}
	mode(true)
	_, again := begin("one")
	if r := <-again; r.err != nil || r.show || r.id != 2 {
		t.Fatalf("reconnect %+v", r)
	}
	third, done3 := begin("new")
	prompt(third)
	mode(false)
	if r := <-done3; r.err == nil {
		t.Fatal("pending client was not reconnected")
	}
	var student, ids, delivery string
	var event int
	if err = f.db.QueryRow("SELECT student_name,(SELECT target_ids FROM power_schedules),(SELECT target_id FROM snapshot_deliveries),(SELECT assigned_id FROM device_events) FROM devices WHERE identity_key='one'").Scan(&student, &ids, &delivery, &event); err != nil || student != "Alice" || ids != "[2,1]" || delivery != "2" || event != 2 {
		t.Fatalf("references %s %s %s %d %v", student, ids, delivery, event, err)
	}
	_, auto := begin("new")
	if r := <-auto; r.err != nil || r.id != 3 || r.show {
		t.Fatalf("auto %+v", r)
	}
	mode(true)
	c, d := begin("two")
	prompt(c)
	mode(false)
	<-d
}

func TestAnnouncementsExplicitTargets(t *testing.T) {
	f := testFederation(t)
	h := NewSettingsHandler(f.settings, f.hub)
	peers := make([]net.Conn, 2)
	for i := range peers {
		a, b := net.Pipe()
		peers[i] = b
		conn := &biz.ClientConn{AssignedID: i + 1, Conn: a, DesktopUI: true, Send: make(chan []byte, 4)}
		f.hub.Register(conn)
		defer func() { f.hub.Unregister(conn); a.Close(); b.Close() }()
	}
	waitFor(t, func() bool { return f.hub.OnlineCount() == 2 })
	request := func(raw string, want int) string {
		w := httptest.NewRecorder()
		h.Announcements(w, httptest.NewRequest("POST", "/api/announcements", strings.NewReader(raw)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	request(`{"action":"notice","text":"bad"}`, 400)
	request(`{"action":"notice","text":"bad","all":true,"target_ids":[1]}`, 400)
	got := request(`{"action":"notice","text":"test <b>","target_ids":[1,1,3]}`, 200)
	if !strings.Contains(got, `"sent":1`) || !strings.Contains(got, `"failed":[3]`) {
		t.Fatal(got)
	}
	read := func(i int, kind string, visible bool) {
		var msg model.DesktopMessage
		peers[i].SetReadDeadline(time.Now().Add(time.Second))
		if err := json.NewDecoder(peers[i]).Decode(&msg); err != nil || msg.Type != kind || msg.Visible != visible {
			t.Fatalf("got %+v %v", msg, err)
		}
	}
	read(0, "notice", false)
	request(`{"action":"show","all":true}`, 200)
	for i := range peers {
		read(i, "number_display", true)
	}
	request(`{"action":"hide","target_ids":[1,2]}`, 200)
	for i := range peers {
		read(i, "number_display", false)
	}
}

func TestChangeConfirmedNumberPreservesOriginalOnConflict(t *testing.T) {
	f := testFederation(t)
	assign := biz.NewIDAssigner(f.devices)
	h := NewTCPHandler(f.hub, f.devices, nil, assign, nil, f.settings, nil, nil)
	if err := f.settings.settingsRepo.SetManualNumbering(true); err != nil {
		t.Fatal(err)
	}
	f.settings.manualNumbering = true
	for i, key := range []string{"a", "b"} {
		id, _, _, err := assign.AssignIdentity("", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.devices.ConfirmNumber(id, i+1, key); err != nil {
			t.Fatal(err)
		}
	}
	a, b := net.Pipe()
	c := &biz.ClientConn{Conn: a, AssignedID: 1, Send: make(chan []byte, 8), DesktopUI: true}
	f.hub.Register(c)
	defer func() { a.Close(); b.Close(); f.hub.Unregister(c) }()
	waitFor(t, func() bool { return f.hub.IsOnline(1) })
	edit := func(n int) error { return h.changeNumber(c, "a", n, f.settings.numberChanged) }
	if err := edit(2); err == nil || !strings.Contains(err.Error(), "占用") {
		t.Fatal("conflict missing", err)
	}
	if id, _, _, err := assign.AssignIdentity("", "a", nil); err != nil || id != 1 {
		t.Fatal("old number lost")
	}
	if err := edit(41); err != nil {
		t.Fatal(err)
	}
	if id, _, _, err := assign.AssignIdentity("", "a", nil); err != nil || id != 41 {
		t.Fatal("new number not persisted")
	}
	if err := edit(42); err == nil {
		t.Fatal("stale old session was allowed to edit again")
	}
}
