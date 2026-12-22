package service

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type DistributionHandler struct {
	mgr       *DistributionManager
	snapshots *SnapshotManager
}

func NewDistributionHandler(mgr *DistributionManager) *DistributionHandler {
	return &DistributionHandler{mgr: mgr}
}

func (h *DistributionHandler) SetSnapshotManager(snapshots *SnapshotManager) { h.snapshots = snapshots }

// ListFiles returns files available on the server (GET /api/distribution/files)
func (h *DistributionHandler) ListFiles(w http.ResponseWriter, r *http.Request) {
	files, err := h.mgr.GetUploadedFiles()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, files)
}

// UploadFile handles file upload using chunked/streaming multi-part form (POST /api/distribution/upload)
func (h *DistributionHandler) UploadFile(w http.ResponseWriter, r *http.Request) {
	h.mgr.fileMu.Lock()
	defer h.mgr.fileMu.Unlock()
	if h.mgr.IsRunning() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "分发中不可覆盖文件"})
		return
	}
	// Stream straight to the atomic staging file. ParseMultipartForm would
	// first spool large uploads to a second copy in /tmp.
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "请使用 multipart 上传文件"})
		return
	}
	file, err := reader.NextPart()
	for err == nil && file.FormName() != "file" {
		file, err = reader.NextPart()
	}
	if err != nil || file.FileName() == "" {
		writeJSON(w, 400, map[string]string{"error": "缺少上传文件"})
		return
	}
	defer file.Close()
	name := filepath.Base(file.FileName())
	if strings.HasPrefix(name, ".") || name == "/" {
		writeJSON(w, 400, map[string]string{"error": "无效的文件名"})
		return
	}
	destPath := filepath.Join(h.mgr.uploadDir, name)
	out, err := os.CreateTemp(h.mgr.uploadDir, ".upload-*")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create target file"})
		return
	}
	defer out.Close()
	defer os.Remove(out.Name())

	size, err := io.Copy(out, file)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to write file content"})
		return
	}

	if err := out.Sync(); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if err := out.Close(); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if err := os.Rename(out.Name(), destPath); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("[dist-upload] successfully uploaded: %s (%d bytes)", name, size)
	writeJSON(w, http.StatusOK, map[string]string{"message": "upload successful", "filename": name})
}

// DeleteFiles deletes selected files (POST /api/distribution/delete)
func (h *DistributionHandler) DeleteFiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Filenames []string `json:"filenames"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	for _, name := range body.Filenames {
		if err := h.mgr.DeleteFile(name); err != nil {
			log.Printf("[dist] failed to delete file %s: %v", name, err)
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "selected files deleted"})
}

// ClearFiles deletes all files (POST /api/distribution/clear)
func (h *DistributionHandler) ClearFiles(w http.ResponseWriter, r *http.Request) {
	if err := h.mgr.ClearAllFiles(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "all files cleared"})
}

// StartTask triggers file distribution to client targets (POST /api/distribution/start)
func (h *DistributionHandler) StartTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Files      []string          `json:"files"`
		SaveDir    string            `json:"save_dir"`
		TargetIDs  []int             `json:"target_ids"`
		OnlineOnly bool              `json:"online_only"`
		Expected   map[string]string `json:"expected_hashes"`
		ServerIP   string            `json:"server_ip"`
		PostCmd    string            `json:"post_cmd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	filesPayload := func() []RelayFile {
		out := make([]RelayFile, 0, len(body.Files))
		for _, name := range body.Files {
			out = append(out, RelayFile{Name: name})
		}
		return out
	}

	if body.OnlineOnly {
		body.TargetIDs = h.mgr.hub.OnlineIDs()
		if len(body.TargetIDs) == 0 {
			writeJSON(w, 400, map[string]string{"error": "当前没有在线设备"})
			return
		}
	}
	task, err := h.mgr.startTask(body.Files, body.SaveDir, body.TargetIDs, body.ServerIP, body.PostCmd, body.Expected)
	if err != nil {
		if len(body.TargetIDs) == 0 && h.snapshots != nil && strings.Contains(err.Error(), "没有可分发的设备") && cloudSnapshotFromContext(r.Context()) != nil {
			h.snapshots.RecordLocalContext(r.Context(), "distribute", "分发文件："+snippet(strings.Join(body.Files, ", "), 80), SnapshotPayload{Files: filesPayload(), SaveDir: body.SaveDir, PostCmd: body.PostCmd}, nil)
			writeJSON(w, http.StatusOK, map[string]string{"status": "cached", "message": "文件已缓存至机房，设备上线后将通过操作快照自动分发"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if (body.OnlineOnly || len(body.TargetIDs) == 0) && h.snapshots != nil {
		h.snapshots.RecordLocalContext(r.Context(), "distribute", "分发文件："+snippet(strings.Join(body.Files, ", "), 80), SnapshotPayload{Files: filesPayload(), SaveDir: body.SaveDir, PostCmd: body.PostCmd}, task.TargetIDs)
	}

	writeJSON(w, http.StatusOK, task)
}

// StopTask cancels the current distribution task (POST /api/distribution/stop)
func (h *DistributionHandler) StopTask(w http.ResponseWriter, r *http.Request) {
	if err := h.mgr.StopTask(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "distribution stopped"})
}

// GetStatus returns the current task progress (GET /api/distribution/status)
func (h *DistributionHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	task := h.mgr.GetActiveTask()
	if task == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":       "idle",
			"suggested_ip": getOutboundIP(),
		})
		return
	}

	writeJSON(w, http.StatusOK, task)
}

// RetryDevice re-starts distribution download for a failed client (POST /api/distribution/retry)
func (h *DistributionHandler) RetryDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceID int `json:"device_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	if err := h.mgr.RetryDevice(body.DeviceID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "retry command sent"})
}

// Precheck triggers connectivity checks to client targets (POST /api/distribution/precheck)
func (h *DistributionHandler) Precheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ServerIP  string `json:"server_ip"`
		TargetIDs []int  `json:"target_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	results, err := h.mgr.RunPrecheck(body.ServerIP, body.TargetIDs)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, results)
}

// ResetTask clears the finished task status (POST /api/distribution/reset)
func (h *DistributionHandler) ResetTask(w http.ResponseWriter, r *http.Request) {
	if err := h.mgr.ResetTask(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "task status reset"})
}
