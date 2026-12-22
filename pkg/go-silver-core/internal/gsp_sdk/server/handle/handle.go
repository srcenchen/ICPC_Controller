package handle

import (
	"encoding/json"
	"go-silver-core/internal/chunk"
	"go-silver-core/internal/gsp"
	"go-silver-core/internal/gsp_sdk/model"
	"go-silver-core/internal/queue"
	"go-silver-core/pkg/mempool"
	"hash/crc32"
	"net"
	"time"
)

// sender 发送方处理接收到的数据，进行对应的操作

// ToolSession Session的一些工具链
type ToolSession interface {
	HasChunk(int64) bool
	ReadChunk(i int64, buf []byte) (int, error)
	CloseConn(conn net.Conn)
	GetChunk() chunk.FileChunk
	GetMemPool() *mempool.MemPool
	GetQueue() queue.DownloadQueue
	AddBlockOwner(i int64, uuid string)
	RemovePeer(addr string)
	AddPeer(uuid string, addr string)
	UpdatePeer(providerUuid string, speed int64)
	IsMain() bool
	AcquireUploadSlot() error
	ReleaseUploadSlot()
}

// GetFileStatus 获取文件信息
func GetFileStatus(conn net.Conn, data []byte, tool ToolSession) {
	ck := tool.GetChunk()
	if ck.FileStat == nil {
		tool.CloseConn(conn)
		return
	}
	resp, _ := json.Marshal(model.GetFileStatusResp{
		FileName:  ck.FileStat.Name(),
		FileSize:  ck.FileStat.Size(),
		ChunkSize: ck.GetChunkSize(),
		ChunkNum:  ck.GetChunkNum(),
	})
	codec := gsp.Codec{}
	codec.EncodeTo(conn, gsp.TypeJSON, resp)
}

// WantChunk 想要这个 chunk
func WantChunk(conn net.Conn, data []byte, tool ToolSession) {
	var wc model.WantChunkReq
	err := json.Unmarshal(data, &wc)
	if err != nil {
		tool.CloseConn(conn)
		return
	}
	q := tool.GetQueue()
	q.Want(wc.Index, conn)
}

// ReportChunk 接收端上报自己拥有了这个块
func ReportChunk(conn net.Conn, data []byte, tool ToolSession) {
	var wc model.ReportChunkReq
	err := json.Unmarshal(data, &wc)
	if err != nil {
		tool.CloseConn(conn)
		return
	}
	tool.AddBlockOwner(wc.Index, wc.UUID)
}

// GetChunk 处理获取指定片的请求处理
// 当接收端发起这个请求，我们就需要开始发送这一个块
func GetChunk(conn net.Conn, data []byte, tool ToolSession) {
	var gc model.GetChunkReq
	if json.Unmarshal(data, &gc) != nil || !tool.HasChunk(gc.Index) {
		tool.CloseConn(conn)
		return
	}
	// Bound both peer and origin uploads. Never wait for a buffer while
	// holding the tracker lock, or a slow disk stalls all peer selection.
	if tool.AcquireUploadSlot() != nil {
		tool.CloseConn(conn)
		return
	}
	defer tool.ReleaseUploadSlot()
	ck := tool.GetChunk()
	mp := tool.GetMemPool()
	buf := mp.Get(ck.GetChunkSize())
	defer mp.Put(buf)
	n, err := tool.ReadChunk(gc.Index, *buf)
	if err != nil {
		tool.CloseConn(conn)
		return
	}
	payload := (*buf)[:n]
	resp, _ := json.Marshal(model.GetChunkResp{Index: gc.Index, Status: true, CheckSum: crc32.ChecksumIEEE(payload)})
	codec := gsp.Codec{}
	_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	defer conn.SetWriteDeadline(time.Time{})
	if codec.EncodeTo(conn, gsp.TypeJSON, resp) != nil || codec.EncodeTo(conn, gsp.TypeFileChunk, payload) != nil {
		tool.CloseConn(conn)
	}
}

// PeerReg 对端注册
func PeerReg(conn net.Conn, data []byte, tool ToolSession) {
	var wc model.PeerRegReq
	err := json.Unmarshal(data, &wc)
	if err != nil {
		tool.CloseConn(conn)
		return
	}
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		tool.CloseConn(conn)
		return
	}
	tool.AddPeer(wc.UUID, net.JoinHostPort(host, wc.Port))
	defer tool.RemovePeer(wc.UUID)
	// A control connection lives for the entire download. It must never
	// reserve a file buffer (otherwise 50 registrations exhaust the pool).
	var buf [1]byte
	_, _ = conn.Read(buf[:])
	tool.CloseConn(conn)
}

// PeerReport 对端信息上报
func PeerReport(conn net.Conn, data []byte, tool ToolSession) {
	var wc model.PeerReportReq
	err := json.Unmarshal(data, &wc)
	if err != nil {
		tool.CloseConn(conn)
		return
	}

	if wc.ProviderUUID != "" {
		tool.UpdatePeer(wc.ProviderUUID, wc.Speed)
	}
}
