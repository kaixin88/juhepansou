package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kaixin88/qidianpansou/catalog"
)

type probeResult struct {
	url     string
	latency time.Duration
}

// downloadAsset downloads asset from the fastest working GitHub mirror,
// verifies size and sha256 digest, and returns the local file path and mirror.
func downloadAsset(ctx context.Context, asset Asset, mirrors catalog.MirrorsFile, destDir string) (string, string, error) {
	if strings.TrimSpace(asset.BrowserDownloadURL) == "" {
		return "", "", fmt.Errorf("发布资产缺少下载地址")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", "", err
	}
	candidates := catalog.ReleaseCandidates(mirrors, asset.BrowserDownloadURL)
	if len(candidates) == 0 {
		return "", "", fmt.Errorf("没有可用的下载节点")
	}
	ordered := orderCandidatesBySpeed(ctx, candidates)
	wantHash, hashErr := parseDigest(asset.Digest)
	if hashErr != nil {
		return "", "", hashErr
	}
	var lastErr error
	for _, cand := range ordered {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		dest := filepath.Join(destDir, safeAssetFilename(asset.Name))
		if err := downloadOne(ctx, cand, dest, asset.Size, wantHash); err != nil {
			lastErr = fmt.Errorf("%s: %w", cand, err)
			_ = os.Remove(dest)
			continue
		}
		return dest, cand, nil
	}
	if lastErr == nil {
		lastErr = errors.New("所有下载节点均失败")
	}
	return "", "", fmt.Errorf("下载更新失败：%w", lastErr)
}

func safeAssetFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "update.bin"
	}
	return name
}

func parseDigest(d string) ([]byte, error) {
	d = strings.TrimSpace(d)
	if d == "" {
		return nil, nil
	}
	lower := strings.ToLower(d)
	if strings.HasPrefix(lower, "sha256:") {
		d = d[len("sha256:"):]
	}
	b, err := hex.DecodeString(strings.TrimSpace(d))
	if err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("发布资产摘要格式无效")
	}
	return b, nil
}

// orderCandidatesBySpeed probes all nodes concurrently with a 1 KiB range
// request and orders reachable ones from fastest to slowest. Unreachable
// candidates are kept at the end as fallbacks.
func orderCandidatesBySpeed(ctx context.Context, candidates []string) []string {
	if len(candidates) <= 1 {
		return candidates
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ch := make(chan probeResult, len(candidates))
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:               nil,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 3 * time.Second,
		},
	}
	for _, u := range candidates {
		go func(target string) {
			start := time.Now()
			req, err := http.NewRequestWithContext(pctx, http.MethodGet, target, nil)
			if err != nil {
				ch <- probeResult{}
				return
			}
			req.Header.Set("Range", "bytes=0-1023")
			req.Header.Set("User-Agent", "qidianpansou-updater/1.0")
			resp, err := client.Do(req)
			if err != nil {
				ch <- probeResult{}
				return
			}
			// Read a small slice so TLS/redirect/first-byte latency is included,
			// then abort the body immediately instead of downloading the asset.
			buf := make([]byte, 1024)
			_, _ = resp.Body.Read(buf)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
				ch <- probeResult{}
				return
			}
			ch <- probeResult{url: target, latency: time.Since(start)}
		}(u)
	}
	lat := map[string]time.Duration{}
	for i := 0; i < len(candidates); i++ {
		select {
		case r := <-ch:
			if r.url != "" {
				lat[r.url] = r.latency
			}
		case <-pctx.Done():
		}
	}
	ordered := append([]string(nil), candidates...)
	sort.SliceStable(ordered, func(i, j int) bool {
		li, oki := lat[ordered[i]]
		lj, okj := lat[ordered[j]]
		if oki && okj {
			return li < lj
		}
		if oki != okj {
			return oki
		}
		return false
	})
	return ordered
}

func downloadOne(ctx context.Context, target, dest string, wantSize int64, wantHash []byte) error {
	dctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "qidianpansou-updater/1.0")
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:               nil,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 5 * time.Second,
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	part := dest + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	var written int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if wantSize > 0 && written+int64(n) > wantSize {
				_ = f.Close()
				_ = os.Remove(part)
				return fmt.Errorf("文件大小超出预期")
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				_ = os.Remove(part)
				return werr
			}
			_, _ = h.Write(buf[:n])
			written += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			_ = os.Remove(part)
			return readErr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	if wantSize > 0 && written != wantSize {
		_ = os.Remove(part)
		return fmt.Errorf("文件大小不匹配（期望 %d，实际 %d）", wantSize, written)
	}
	if len(wantHash) > 0 {
		got := h.Sum(nil)
		if !strings.EqualFold(hex.EncodeToString(got), hex.EncodeToString(wantHash)) {
			_ = os.Remove(part)
			return fmt.Errorf("SHA256 校验失败")
		}
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return err
	}
	return nil
}