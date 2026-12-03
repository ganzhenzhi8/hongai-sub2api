package rolling

// The application may download and stage a release, but only the host publisher
// is allowed to start containers, change routes, and retire the predecessor.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func CoordinatedUpdates() bool {
	return Enabled() && filepath.IsAbs(os.Getenv("HONGAI_ROLLING_UPDATE_DIR")) &&
		filepath.IsAbs(os.Getenv("HONGAI_ROLLING_DEPLOY_SOCKET"))
}

type pendingRelease struct {
	Instance string `json:"instance"`
	SHA256 string `json:"sha256"`
}

func deploymentRPC(ctx context.Context, path string, payload any) error {
	if !CoordinatedUpdates() { return fmt.Errorf("平滑发布器尚未配置") }
	raw, err := json.Marshal(payload)
	if err != nil { return err }
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 3*time.Second}).DialContext(ctx, "unix", os.Getenv("HONGAI_ROLLING_DEPLOY_SOCKET"))
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport:transport, Timeout:5*time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://publisher"+path, strings.NewReader(string(raw)))
	if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil { return fmt.Errorf("无法连接平滑发布器: %w", err) }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("平滑发布器拒绝操作: %s", strings.TrimSpace(string(body)))
	}
	return nil
}

// StageRelease never modifies the executable or its rollback copy.
func StageRelease(ctx context.Context, source string) error {
	if err := deploymentRPC(ctx, "/prepare", pendingRelease{Instance:current.cfg.Instance}); err != nil { return err }
	dir := os.Getenv("HONGAI_ROLLING_UPDATE_DIR")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 { return fmt.Errorf("更新暂存目录必须私有且存在") }
	in, err := os.Open(source)
	if err != nil { return err }
	defer in.Close()
	out, err := os.CreateTemp(dir, ".binary-")
	if err != nil { return err }
	name := out.Name()
	defer os.Remove(name)
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), in)
	if err == nil { err = out.Chmod(0755) }
	if err == nil { err = out.Sync() }
	closeErr := out.Close()
	if err == nil { err = closeErr }
	if err != nil { return err }
	if err = os.Rename(name, filepath.Join(dir, "pending.binary")); err != nil { return err }
	manifest, err := os.CreateTemp(dir, ".manifest-")
	if err != nil { return err }
	defer os.Remove(manifest.Name())
	err = json.NewEncoder(manifest).Encode(pendingRelease{current.cfg.Instance, hex.EncodeToString(hash.Sum(nil))})
	if err == nil { err = manifest.Sync() }
	closeErr = manifest.Close()
	if err == nil { err = closeErr }
	if err != nil { return err }
	return os.Rename(manifest.Name(), filepath.Join(dir, "pending.json"))
}

// RequestDeployment acknowledges a durable host-side job; it never calls Exit.
func RequestDeployment(ctx context.Context) error {
	pending := pendingRelease{Instance:current.cfg.Instance}
	raw, err := os.ReadFile(filepath.Join(os.Getenv("HONGAI_ROLLING_UPDATE_DIR"), "pending.json"))
	if err == nil {
		if err := json.Unmarshal(raw, &pending); err != nil { return err }
		if pending.Instance != current.cfg.Instance || len(pending.SHA256) != 64 { return fmt.Errorf("暂存更新与当前实例不匹配") }
	} else if !os.IsNotExist(err) { return err }
	return deploymentRPC(ctx, "/restart", pending)
}
