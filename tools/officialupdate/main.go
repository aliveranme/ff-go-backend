// Command officialupdate checks the official hot-update endpoint, reuses a
// verified local package when present, and downloads only when the version or
// checksum changed. It intentionally has no dependency on the reverse-engineering
// project; the baseline APK and cache live inside this repository.
package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type protocolFile struct {
	Key string `json:"key"`
	IV  string `json:"iv"`
}

type updateData struct {
	NewVer int64  `json:"new_ver"`
	MD5    string `json:"md5"`
	CDN    string `json:"cdn"`
	Size   int64  `json:"size"`
}

type updateResponse struct {
	Errcode int        `json:"errcode"`
	Errmsg  string     `json:"errmsg"`
	Data    updateData `json:"data"`
}

type result struct {
	Version int64  `json:"version"`
	MD5     string `json:"md5"`
	Path    string `json:"path,omitempty"`
	Size    int64  `json:"size"`
	Cached  bool   `json:"cached"`
}

func main() {
	var (
		base         = flag.String("base", "http://update.xiaohoutiaotiao.com", "official update host")
		hotver       = flag.Int64("hotver", 0, "current hot version (0 asks for the latest)")
		ver          = flag.String("ver", "2.1.02", "APK versionName")
		platform     = flag.String("platform", "android", "platform")
		channel      = flag.String("channel", "guanfang", "channel")
		pkg          = flag.String("package", "com.xhtt.app.fzjh", "package name")
		uuid         = flag.String("uuid", "a7ba4ae4ece31e56a2efa5226308fe4f", "device uuid header")
		cacheDir     = flag.String("cache", filepath.Join("third_party", "official", "hotupdate"), "cache directory")
		protocolPath = flag.String("protocol-config", filepath.Join("config", "protocol.json"), "protocol config with bootstrap key/iv")
		noDownload   = flag.Bool("check-only", false, "only check, do not download")
	)
	flag.Parse()

	key, iv, err := loadProtocol(*protocolPath)
	must(err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	body, err := checkUpdate(ctx, *base, *hotver, *ver, *platform, *channel, *pkg, *uuid)
	if err != nil {
		if cached, ok := latestCached(*cacheDir); ok {
			fmt.Fprintf(os.Stderr, "official update unavailable (%v); using cached %d\n", err, cached.Version)
			emit(cached)
			return
		}
		must(err)
	}
	plain := body
	if decoded, decErr := protocol.DecryptContainer(body, protocol.DefaultBootstrapMagic, key, iv); decErr == nil {
		plain = decoded
	}
	var resp updateResponse
	if err := json.Unmarshal(plain, &resp); err != nil {
		fmt.Fprintln(os.Stderr, string(plain))
		must(fmt.Errorf("decode update response: %w", err))
	}
	if resp.Errcode != 0 || resp.Data.NewVer <= 0 || resp.Data.MD5 == "" {
		fmt.Fprintf(os.Stderr, "no update: errcode=%d errmsg=%s\n", resp.Errcode, resp.Errmsg)
		if cached, ok := latestCached(*cacheDir); ok {
			emit(cached)
			return
		}
		os.Exit(0)
	}
	if resp.Data.CDN == "" {
		must(errors.New("update response has no cdn"))
	}

	dir := filepath.Join(*cacheDir, strconv.FormatInt(resp.Data.NewVer, 10)+"-"+strings.ToLower(resp.Data.MD5))
	target := filepath.Join(dir, "updatePackage")
	if validMD5(target, resp.Data.MD5) {
		emit(result{Version: resp.Data.NewVer, MD5: resp.Data.MD5, Path: target, Size: fileSize(target), Cached: true})
		return
	}
	if *noDownload {
		emit(result{Version: resp.Data.NewVer, MD5: resp.Data.MD5, Size: resp.Data.Size})
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		must(err)
	}
	tmp := target + ".part"
	if err := download(ctx, resp.Data.CDN, tmp); err != nil {
		must(err)
	}
	if !validMD5(tmp, resp.Data.MD5) {
		_ = os.Remove(tmp)
		must(fmt.Errorf("download checksum mismatch: want %s", resp.Data.MD5))
	}
	if err := os.Rename(tmp, target); err != nil {
		must(err)
	}
	emit(result{Version: resp.Data.NewVer, MD5: resp.Data.MD5, Path: target, Size: fileSize(target), Cached: false})
}

// latestCached returns the highest verified cached package. It is used when
// the official endpoint is temporarily unavailable so builds remain
// reproducible offline without falling back to another project's artifacts.
func latestCached(root string) (result, bool) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return result{}, false
	}
	var best result
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		parts := strings.SplitN(entry.Name(), "-", 2)
		if len(parts) != 2 {
			continue
		}
		version, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || version <= best.Version {
			continue
		}
		path := filepath.Join(root, entry.Name(), "updatePackage")
		if !validMD5(path, parts[1]) {
			continue
		}
		best = result{Version: version, MD5: parts[1], Path: path, Size: fileSize(path), Cached: true}
	}
	return best, best.Version > 0
}

func checkUpdate(ctx context.Context, base string, hotver int64, ver, platform, channel, pkg, uuid string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/checkUpdate", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("uuid", uuid)
	req.Header.Set("hotver", strconv.FormatInt(hotver, 10))
	req.Header.Set("ver", ver)
	req.Header.Set("platform", platform)
	req.Header.Set("channel", channel)
	req.Header.Set("package", pkg)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("checkUpdate status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func download(ctx context.Context, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", url, resp.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func loadProtocol(path string) ([]byte, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var cfg protocolFile
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, nil, err
	}
	return []byte(cfg.Key), []byte(cfg.IV), nil
}

func validMD5(path, want string) bool {
	sum, err := fileMD5(path)
	return err == nil && strings.EqualFold(sum, want)
}

func fileMD5(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func emit(r result) {
	raw, _ := json.MarshalIndent(r, "", "  ")
	fmt.Println(string(raw))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "officialupdate:", err)
		os.Exit(1)
	}
}
