package routecontrol

import (
	"bytes"
	"context"
	"crypto/rand"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"io"
	"net/http"
	"net/http/httptrace"
	"time"
)

const speedByteLimit int64 = 64 * 1024 * 1024
const speedMinimum int64 = 256 * 1024
const speedPhaseTime = 10 * time.Second

func finishTransfer(part *model.TransferResult, start time.Time) {
	part.DurationMS = time.Since(start).Milliseconds()
	if part.DurationMS < 1 {
		part.DurationMS = 1
	}
	part.Mbps = float64(part.Bytes) * 8 / (float64(part.DurationMS) * 1000)
	if part.Error == "" && part.Bytes < speedMinimum {
		part.Error = "speed_sample_too_small"
	}
	if part.Error == "" {
		part.Status = "ok"
	} else {
		part.Status = "failed"
	}
}

// Transfers use the verified PROBE SOCKS transport. Bodies stay in bounded
// memory, never in files. Upload counts completed HTTP requests, not buffers.
func (m *Manager) measureSpeed(ctx context.Context, client *http.Client) *model.SpeedResult {
	out := &model.SpeedResult{}
	out.Download = m.speedDownload(ctx, client)
	if ctx.Err() != nil {
		out.Upload = model.TransferResult{Status: "failed", Error: "speed_canceled"}
		return out
	}
	out.Upload = m.speedUpload(ctx, client)
	return out
}
func (m *Manager) speedDownload(parent context.Context, client *http.Client) (part model.TransferResult) {
	ctx, cancel := context.WithTimeout(parent, speedPhaseTime)
	defer cancel()
	start := time.Now()
	defer finishTransfer(&part, start)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.SpeedDownloadURL, nil)
	if err != nil {
		part.Error = "speed_download_failed"
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache, no-store")
	resp, err := client.Do(req)
	if err != nil {
		part.Error = "speed_download_failed"
		return
	}
	defer resp.Body.Close()
	part.HTTPStatus = resp.StatusCode
	if resp.StatusCode != 200 {
		part.Error = "unexpected_http_status"
		return
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		part.Error = "speed_response_invalid"
		return
	}
	part.Bytes, err = io.CopyBuffer(io.Discard, io.LimitReader(resp.Body, speedByteLimit), make([]byte, 32*1024))
	part.Limited = part.Bytes == speedByteLimit || ctx.Err() == context.DeadlineExceeded
	if parent.Err() != nil {
		part.Error = "speed_canceled"
	} else if err != nil && ctx.Err() != context.DeadlineExceeded {
		part.Error = "speed_download_failed"
	}
	return
}
func (m *Manager) speedUpload(parent context.Context, client *http.Client) (part model.TransferResult) {
	ctx, cancel := context.WithTimeout(parent, speedPhaseTime)
	defer cancel()
	start := time.Now()
	defer finishTransfer(&part, start)
	payload := make([]byte, 4*1024*1024)
	if _, err := rand.Read(payload); err != nil {
		part.Error = "speed_upload_failed"
		return
	}
	chunk := int64(256 * 1024)
	for part.Bytes < speedByteLimit && ctx.Err() == nil {
		size := min(chunk, speedByteLimit-part.Bytes)
		wrote := make(chan error, 1)
		trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
			select {
			case wrote <- info.Err:
			default:
			}
		}}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, m.SpeedUploadURL, bytes.NewReader(payload[:int(size)]))
		if err != nil {
			part.Error = "speed_upload_failed"
			return
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("Cache-Control", "no-cache, no-store")
		before := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() == nil {
				part.Error = "speed_upload_failed"
			}
			break
		}
		part.HTTPStatus = resp.StatusCode
		_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode != 200 && resp.StatusCode != 204 {
			part.Error = "unexpected_http_status"
			break
		}
		var writeErr error
		select {
		case writeErr = <-wrote:
		case <-ctx.Done():
			writeErr = ctx.Err()
		}
		if readErr != nil || writeErr != nil {
			if ctx.Err() == nil {
				part.Error = "speed_upload_failed"
			}
			break
		}
		part.Bytes += size
		if time.Since(before) < time.Second && chunk < int64(len(payload)) {
			chunk = min(chunk*2, int64(len(payload)))
		}
	}
	part.Limited = part.Bytes == speedByteLimit || ctx.Err() == context.DeadlineExceeded
	if parent.Err() != nil {
		part.Error = "speed_canceled"
	}
	return
}
