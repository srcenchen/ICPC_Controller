package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const relayBlock = 2 << 20
const relayWorkers = 4

var errNoRanges = errors.New("云端不支持分段下载")
var relayHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func pullVerifiedFile(ctx context.Context, cfg DeploymentConfig, file RelayFile, path, endpoint string) error {
	if b, err := hex.DecodeString(file.SHA256); err != nil || len(b) != 32 || file.Size < 0 {
		return fmt.Errorf("无效的文件摘要或长度")
	}
	if info, err := os.Stat(path); err == nil && info.Size() == file.Size {
		if digest, err := fileSHA256(path); err == nil && digest == file.SHA256 {
			return nil
		}
	}
	tmp := filepath.Join(filepath.Dir(path), "."+file.SHA256+".part")
	parallel := file.Size >= 4*relayBlock
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		offset, err := out.Seek(0, io.SeekEnd)
		if err == nil && offset > file.Size {
			if err = out.Truncate(0); err == nil {
				offset, err = out.Seek(0, io.SeekStart)
			}
		}
		if err == nil && offset < file.Size {
			if parallel {
				err = pullRanges(ctx, cfg, file, endpoint, out, offset)
				if errors.Is(err, errNoRanges) {
					parallel = false
					err = pullStream(ctx, cfg, file, endpoint, out, 0)
				}
			} else {
				err = pullStream(ctx, cfg, file, endpoint, out, offset)
			}
		}
		if err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			digest, readErr := fileSHA256(tmp)
			if readErr != nil {
				return readErr
			}
			if digest == file.SHA256 {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return os.Rename(tmp, path)
			}
			err = fmt.Errorf("文件 SHA-256 不一致")
			if e := os.Remove(tmp); e != nil {
				return e
			}
			parallel = false
		}
		last = err
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 300 * time.Millisecond):
			}
		}
	}
	return last
}

func relayGet(ctx context.Context, cfg DeploymentConfig, endpoint, rng string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.CloudURL+endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Accept-Encoding", "identity")
	if rng != "" {
		req.Header.Set("Range", "bytes="+rng)
	}
	return relayHTTP.Do(req)
}

// Keep the on-disk partial file a verified-length contiguous prefix. Each
// worker may run ahead by one block, regardless of the size of the source.
func pullRanges(parent context.Context, cfg DeploymentConfig, file RelayFile, endpoint string, out io.Writer, offset int64) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type result struct {
		buf []byte
		err error
	}
	var pending []chan result
	for offset < file.Size || len(pending) > 0 {
		for offset < file.Size && len(pending) < relayWorkers {
			start := offset
			offset += min(int64(relayBlock), file.Size-offset)
			end := offset - 1
			done := make(chan result, 1)
			pending = append(pending, done)
			go func() {
				buf := make([]byte, end-start+1)
				var err error
				for attempt := 0; attempt < 3; attempt++ {
					err = readRelayRange(ctx, cfg, endpoint, file.Size, start, end, buf)
					if err == nil || errors.Is(err, errNoRanges) || ctx.Err() != nil {
						break
					}
					if attempt < 2 {
						select {
						case <-ctx.Done():
						case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
						}
					}
				}
				done <- result{buf, err}
			}()
		}
		r := <-pending[0]
		pending = pending[1:]
		if r.err != nil {
			return r.err
		}
		if n, err := out.Write(r.buf); err != nil {
			return err
		} else if n != len(r.buf) {
			return io.ErrShortWrite
		}
	}
	return nil
}

func readRelayRange(parent context.Context, cfg DeploymentConfig, endpoint string, size, start, end int64, buf []byte) error {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	resp, err := relayGet(ctx, cfg, endpoint, fmt.Sprintf("%d-%d", start, end))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 || resp.StatusCode == 416 {
		return errNoRanges
	}
	if resp.StatusCode != 206 || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, end, size) {
		return fmt.Errorf("分段响应无效 HTTP %d (%d-%d)", resp.StatusCode, start, end)
	}
	if _, err = io.ReadFull(resp.Body, buf); err != nil {
		return err
	}
	var extra [1]byte
	if n, err := resp.Body.Read(extra[:]); n != 0 || err != io.EOF {
		return fmt.Errorf("分段长度不一致")
	}
	return nil
}

func pullStream(parent context.Context, cfg DeploymentConfig, file RelayFile, endpoint string, out *os.File, offset int64) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// A slow but active link can run indefinitely. A silent one must resume.
	watchdog := time.AfterFunc(45*time.Second, cancel)
	defer watchdog.Stop()
	rng := ""
	if offset > 0 {
		rng = fmt.Sprintf("%d-", offset)
	}
	resp, err := relayGet(ctx, cfg, endpoint, rng)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		offset = 0
		if err = out.Truncate(0); err != nil {
			return err
		}
		if _, err = out.Seek(0, io.SeekStart); err != nil {
			return err
		}
	} else if resp.StatusCode != 206 || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, file.Size-1, file.Size) {
		return fmt.Errorf("云端文件响应无效 HTTP %d", resp.StatusCode)
	}
	b := make([]byte, 128<<10)
	for {
		n, readErr := resp.Body.Read(b)
		if n > 0 {
			watchdog.Reset(45 * time.Second)
			if int64(n) > file.Size-offset {
				return fmt.Errorf("文件长度超出清单")
			}
			if _, err := out.Write(b[:n]); err != nil {
				return err
			}
			offset += int64(n)
		}
		if readErr == io.EOF {
			if offset != file.Size {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
