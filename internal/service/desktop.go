package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"ICPCRemoteControl/internal/biz"
	"ICPCRemoteControl/internal/data"
	"ICPCRemoteControl/internal/model"
)

// Numbering is room-local. The cloud can proxy this setting without access
// to the rest of the relay's deployment configuration or node credentials.
func (h *SettingsHandler) Numbering(w http.ResponseWriter, r *http.Request) {
	s := h.settings
	if r.Method == http.MethodGet {
		s.numberMu.RLock()
		enabled := s.manualNumbering
		s.numberMu.RUnlock()
		writeJSON(w, 200, map[string]bool{"manual": enabled})
		return
	}
	var body struct {
		Manual *bool `json:"manual"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Manual == nil || s.GetDeployment().Mode == "cloud" || s.settingsRepo == nil {
		writeJSON(w, 400, map[string]string{"error": "请在机房内设置编号模式"})
		return
	}
	s.numberMu.Lock()
	defer s.numberMu.Unlock()
	if *body.Manual != s.manualNumbering {
		if DistributionMgr != nil && DistributionMgr.IsRunning() {
			writeJSON(w, 409, map[string]string{"error": "请先结束文件分发再切换编号模式"})
			return
		}
		if err := s.settingsRepo.SetManualNumbering(*body.Manual); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		s.manualNumbering = *body.Manual
		close(s.numberChanged)
		s.numberChanged = make(chan struct{})
		h.hub.KickAll()
		// Retry targets are numeric. They may now refer to different machines.
		if DistributionMgr != nil {
			_ = DistributionMgr.ResetTask()
		}
		h.hub.BroadcastAdminEvent("device_updated", map[string]bool{"renumber": true})
	}
	writeJSON(w, 200, map[string]bool{"manual": s.manualNumbering})
}

func (h *SettingsHandler) Announcements(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action  string `json:"action"`
		Text    string `json:"text"`
		All     bool   `json:"all"`
		Targets []int  `json:"target_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body) != nil || body.All == (len(body.Targets) > 0) || h.settings.GetDeployment().Mode == "cloud" {
		writeJSON(w, 400, map[string]string{"error": "请指定目标设备或选择全部在线"})
		return
	}
	msg := model.DesktopMessage{Type: "number_display", Visible: body.Action == "show"}
	switch body.Action {
	case "notice":
		msg.Type = "notice"
		msg.Text = strings.TrimSpace(body.Text)
		if msg.Text == "" || utf8.RuneCountInString(msg.Text) > 1000 || strings.ContainsRune(msg.Text, 0) {
			writeJSON(w, 400, map[string]string{"error": "通知内容须为 1–1000 个字符"})
			return
		}
	case "show", "hide":
	default:
		writeJSON(w, 400, map[string]string{"error": "未知操作"})
		return
	}
	ids := body.Targets
	if body.All {
		ids = h.hub.OnlineIDs()
	}
	for _, id := range ids {
		if id <= 0 {
			writeJSON(w, 400, map[string]string{"error": "设备编号无效"})
			return
		}
	}
	raw, _ := json.Marshal(msg)
	raw = append(raw, '\n')
	sent := 0
	failed := []int{}
	seen := map[int]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		client := h.hub.GetClient(id)
		if client == nil || !client.DesktopUI || !h.hub.TrySend(id, raw) {
			failed = append(failed, id)
		} else {
			sent++
		}
	}
	writeJSON(w, 200, map[string]any{"sent": sent, "failed": failed})
}

// Called with numberMu read-locked. The lock is released during user input,
// and a mode change interrupts all pending handshakes, including offline resets.
func (h *TCPHandler) registerNumber(conn net.Conn, reader *bufio.Reader, req model.RegisterRequest) (int, *model.Device, bool, error) {
	id, device, _, err := h.idAssigner.AssignIdentity(req.MacAddress, req.IdentityKey, req.AssignedID)
	if err != nil || !h.settings.manualNumbering {
		return id, device, false, err
	}
	var pending bool
	var identity string
	if err = h.deviceRepo.QueryRow("SELECT previous_number>=0, identity_key FROM devices WHERE assigned_id=?", id).Scan(&pending, &identity); err != nil || !pending {
		return id, device, false, err
	}
	if !req.DesktopUI {
		return 0, nil, false, fmt.Errorf("手动编号需要升级客户端")
	}
	changed := h.settings.numberChanged
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-changed:
			conn.Close()
		case <-stop:
		}
	}()
	prefix := h.settings.GetHostnamePrefix()
	if err = h.deviceRepo.Exec("UPDATE devices SET hostname=? WHERE assigned_id=? AND identity_key=? AND previous_number>=0", fmt.Sprintf("%s-%d", prefix, id), id, identity); err != nil {
		return 0, nil, false, err
	}
	h.hub.BroadcastAdminEvent("device_updated", map[string]int{"assigned_id": id})
	prompt := model.RegisterResponse{Type: "number_required", AssignedID: id, HostnamePrefix: prefix, ManualNumbering: true}
	for {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err = json.NewEncoder(conn).Encode(prompt); err != nil {
			return 0, nil, false, err
		}
		h.settings.numberMu.RUnlock()
		conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		var choice model.NumberRequest
		for {
			var line string
			line, err = reader.ReadString('\n')
			if err != nil {
				break
			}
			err = json.Unmarshal([]byte(line), &choice)
			if err != nil || choice.Type != "number_wait" {
				break
			}
			conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		}
		h.settings.numberMu.RLock()
		if err != nil {
			return 0, nil, false, err
		}
		if changed != h.settings.numberChanged || choice.Type != "number_request" {
			return 0, nil, false, fmt.Errorf("登记会话已失效")
		}
		if choice.Number < 1 || choice.Number > 8999 {
			prompt.Error = "请输入 1–8999 之间的编号"
			continue
		}
		err = h.deviceRepo.ConfirmNumber(id, choice.Number, identity)
		if errors.Is(err, data.ErrNumberTaken) {
			prompt.Error = fmt.Sprintf("编号 %d 已被占用，请选择其他编号", choice.Number)
			continue
		}
		if err != nil {
			return 0, nil, false, err
		}
		device, err = h.deviceRepo.GetByAssignedID(choice.Number)
		return choice.Number, device, true, err
	}
}

// A registered machine may change only its own number, in manual mode.
// Keep the original session on conflicts and reconnect on success so every
// command, screen and check-in uses the new identity consistently.
func (h *TCPHandler) changeNumber(client *biz.ClientConn, identity string, number int, epoch <-chan struct{}) error {
	h.settings.numberMu.Lock()
	defer h.settings.numberMu.Unlock()
	if !h.settings.manualNumbering || h.settings.numberChanged != epoch || !client.DesktopUI || h.hub.GetClient(client.AssignedID) != client {
		return fmt.Errorf("当前会话不能修改编号，请检查手动编号开关")
	}
	if DistributionMgr != nil && DistributionMgr.IsRunning() {
		return fmt.Errorf("文件分发期间不能修改编号，请稍后重试")
	}
	if number == client.AssignedID {
		return nil
	}
	if err := h.deviceRepo.ChangeNumber(client.AssignedID, number, identity); err != nil {
		if errors.Is(err, data.ErrNumberTaken) {
			return fmt.Errorf("编号 %d 已被占用，请选择其他编号", number)
		}
		return err
	}
	if DistributionMgr != nil {
		if task := DistributionMgr.GetActiveTask(); task != nil {
			task.mu.RLock()
			affected := task.Progresses[client.AssignedID] != nil || task.Progresses[number] != nil
			task.mu.RUnlock()
			if affected {
				_ = DistributionMgr.ResetTask()
			}
		}
	}
	return nil
}
