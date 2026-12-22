package server

import (
	"errors"
	"go-silver-core/internal/chunk"
	"go-silver-core/internal/queue"
	"go-silver-core/pkg/mempool"
	"time"
)

// GetMemPool 获取内存池
func (s *Session) GetMemPool() *mempool.MemPool {
	return s.memPool
}

// GetChunk 获取块实体
func (s *Session) GetChunk() chunk.FileChunk {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.chunkProvider
}

// ReadChunk 获取Chunk块
func (s *Session) ReadChunk(i int64, buf []byte) (int, error) {
	provider := s.GetChunk()
	return provider.ReadChunk(i, buf)
}

// GetQueue 获取队列
func (s *Session) GetQueue() queue.DownloadQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queue == nil {
		s.queue = &queue2{s: s}
	}
	return s.queue
}

// HasChunk only publishes peer chunks after the complete write.
func (s *Session) HasChunk(i int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.chunkProvider.FileStat == nil || i < 0 || i >= s.chunkProvider.GetChunkNum() {
		return false
	}
	_, ready := s.chunkHash[i]
	return s.isMain || ready
}

// AddChunk 添加文件块哈希
func (s *Session) AddChunk(i int64, checksum uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.chunkHash[i]; !ok {
		s.chunkHash[i] = checksum
	}
}

// UpdatePeer 更新Peer信息，减少其并发连接数并更新最大速度
func (s *Session) UpdatePeer(providerUuid string, speed int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if peer, ok := s.Peers[providerUuid]; ok && peer != nil {
		if peer.connNum > 0 {
			peer.connNum--
		}
		if speed > 0 {
			peer.maxSpeed = max(peer.maxSpeed, speed)
		} else {
			peer.cooldown = time.Now().Add(30 * time.Second)
		}
	}
}

// IsMain 是否为主发送端
func (s *Session) IsMain() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isMain
}

// AcquireUploadSlot 申请一个并发上传槽，如果满了会阻塞以防止服务被拖垮
func (s *Session) AcquireUploadSlot() error {
	select {
	case s.uploadSem <- struct{}{}:
		return nil
	case <-s.done:
		return errors.New("session stopped")
	}
}

// ReleaseUploadSlot 释放并发上传槽
func (s *Session) ReleaseUploadSlot() {
	select {
	case <-s.uploadSem:
	default:
	}
}
