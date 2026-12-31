// Package updater 实现 mfn-bridge 的版本检查、SHA256SUMS 校验与原子原地自更新能力。
package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultReleaseBaseURL 是 mfn-bridge 官方发布目录根地址。
	DefaultReleaseBaseURL = "https://releases.meifannao.cn/mfn-bridge"
	maxChecksumsBytes     = 1 << 20   // 1 MiB
	maxArtifactBytes      = 128 << 20 // 128 MiB
)

// ReleaseInfo 描述一次已解析的可升级发布版本与目标产物信息。
type ReleaseInfo struct {
	Version      string `json:"version"`
	BaseURL      string `json:"baseUrl"`
	Filename     string `json:"filename"`
	DownloadURL  string `json:"downloadUrl"`
	ChecksumsURL string `json:"checksumsUrl"`
	ChecksumsRaw string `json:"-"`
}

// ArtifactFilename 返回当前操作系统与架构对应的标准 CLI 发布产物文件名。
func ArtifactFilename(version, goos, goarch string) string {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if goos == "windows" {
		return fmt.Sprintf("mfn-bridge_%s_windows_%s.exe", ver, goarch)
	}
	return fmt.Sprintf("mfn-bridge_%s_%s_%s.tar.gz", ver, goos, goarch)
}

// CompareSemver 对比两个语义化版本号（支持可选 v 前缀与预发布后缀）：
// 返回 -1 表示 current < target（需要更新），0 表示相等，1 表示 current > target。
func CompareSemver(current, target string) int {
	curCore, curPre := splitSemver(current)
	tgtCore, tgtPre := splitSemver(target)
	for i := 0; i < 3; i++ {
		if curCore[i] < tgtCore[i] {
			return -1
		}
		if curCore[i] > tgtCore[i] {
			return 1
		}
	}
	if curPre == tgtPre {
		return 0
	}
	// 无预发布后缀的正式版高于同主次补丁号的预发布版。
	if curPre == "" {
		return 1
	}
	if tgtPre == "" {
		return -1
	}
	return strings.Compare(curPre, tgtPre)
}

func splitSemver(raw string) ([3]int, string) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	var core [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		if n, err := strconv.Atoi(strings.TrimSpace(parts[i])); err == nil && n >= 0 {
			core[i] = n
		}
	}
	return core, pre
}

// VerifySHA256 依据 SHA256SUMS 清单强校验本地下载产物的完整性。
func VerifySHA256(filePath, filename, checksumsBody string) error {
	expected := ""
	for _, line := range strings.Split(checksumsBody, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == filename {
			expected = strings.ToLower(fields[0])
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("SHA256SUMS 中未找到 %s", filename)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != expected {
		return fmt.Errorf("SHA256 校验失败: got %s want %s", got, expected)
	}
	return nil
}

// FetchServerSkillVersion 从站点的公开只读 skill-bundle.json 端点查询服务端期望的客户端版本号。
func FetchServerSkillVersion(ctx context.Context, serverOrigin string) (string, error) {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" {
		return "", errors.New("缺少站点地址 serverOrigin")
	}
	body, err := FetchText(ctx, origin+"/api/bridge/download/skill-bundle.json")
	if err != nil {
		return "", err
	}
	var env struct {
		Data struct {
			Version string `json:"version"`
		} `json:"data"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		return "", fmt.Errorf("解析服务端版本信息失败: %w", err)
	}
	ver := strings.TrimSpace(env.Data.Version)
	if ver == "" {
		ver = strings.TrimSpace(env.Version)
	}
	if ver == "" {
		return "", errors.New("服务端未返回有效版本号")
	}
	return ver, nil
}

// ResolveRelease 从指定发布目录读取 SHA256SUMS 并解析当前平台的目标升级产物。
// 若 targetVersion 为空，将自动从 SHA256SUMS 中挑选匹配当前 os/arch 的最高版本号。
func ResolveRelease(ctx context.Context, baseURL, targetVersion, goos, goarch string) (ReleaseInfo, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ReleaseInfo{}, errors.New("缺少发布目录地址 baseURL")
	}
	checksumsURL := base + "/SHA256SUMS"
	checksumsBody, err := FetchText(ctx, checksumsURL)
	if err != nil {
		return ReleaseInfo{}, err
	}
	ver := strings.TrimPrefix(strings.TrimSpace(targetVersion), "v")
	filename := ""
	if ver != "" {
		filename = ArtifactFilename(ver, goos, goarch)
	} else {
		ver, filename = detectLatestInChecksums(checksumsBody, goos, goarch)
		if ver == "" || filename == "" {
			return ReleaseInfo{}, fmt.Errorf("SHA256SUMS 中未找到适用于 %s/%s 的 mfn-bridge 产物", goos, goarch)
		}
	}
	return ReleaseInfo{
		Version:      ver,
		BaseURL:      base,
		Filename:     filename,
		DownloadURL:  base + "/" + url.PathEscape(filename),
		ChecksumsURL: checksumsURL,
		ChecksumsRaw: checksumsBody,
	}, nil
}

func detectLatestInChecksums(checksumsBody, goos, goarch string) (string, string) {
	suffix := fmt.Sprintf("_%s_%s.tar.gz", goos, goarch)
	if goos == "windows" {
		suffix = fmt.Sprintf("_windows_%s.exe", goarch)
	}
	const prefix = "mfn-bridge_"
	bestVer := ""
	bestFile := ""
	for _, line := range strings.Split(checksumsBody, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
			continue
		}
		ver := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		if ver == "" {
			continue
		}
		if bestVer == "" || CompareSemver(bestVer, ver) < 0 {
			bestVer = ver
			bestFile = name
		}
	}
	return bestVer, bestFile
}

// FetchText 下载小体积发布元数据文件（限 1 MiB）。
func FetchText(ctx context.Context, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 %s 失败: HTTP %d", targetURL, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumsBytes))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ApplySelfUpdate 下载发布产物、执行 SHA256SUMS 强校验、解包并原子替换当前可执行文件。
func ApplySelfUpdate(ctx context.Context, info ReleaseInfo) error {
	if strings.TrimSpace(info.DownloadURL) == "" || strings.TrimSpace(info.Filename) == "" {
		return errors.New("升级产物信息不完整")
	}
	checksums := info.ChecksumsRaw
	if strings.TrimSpace(checksums) == "" {
		var err error
		checksums, err = FetchText(ctx, info.ChecksumsURL)
		if err != nil {
			return err
		}
	}
	tmpDir, err := os.MkdirTemp("", "mfn-bridge-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	artifactPath := filepath.Join(tmpDir, filepath.Base(info.Filename))
	if err := downloadFile(ctx, info.DownloadURL, artifactPath); err != nil {
		return err
	}
	if err := VerifySHA256(artifactPath, info.Filename, checksums); err != nil {
		return err
	}

	newBinPath := artifactPath
	if strings.HasSuffix(strings.ToLower(info.Filename), ".tar.gz") {
		extracted, err := extractBinaryFromTarGz(artifactPath, tmpDir)
		if err != nil {
			return err
		}
		newBinPath = extracted
	}
	return ReplaceBinary(newBinPath)
}

// SelfUpdateHint 生成适用于当前操作系统的手动升级命令提示。
func SelfUpdateHint(baseURL, version string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = DefaultReleaseBaseURL + "/v" + strings.TrimPrefix(strings.TrimSpace(version), "v")
	}
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("Windows 请运行 PowerShell 升级：\n  irm %s/install.ps1 | iex\n目标文件：%s", base, ArtifactFilename(version, runtime.GOOS, runtime.GOARCH))
	}
	return fmt.Sprintf("macOS / Linux 可直接执行一键升级脚本：\n  curl -fsSL %s/install.sh | sh\n目标文件：%s", base, ArtifactFilename(version, runtime.GOOS, runtime.GOARCH))
}

// ReplaceBinary 原子替换当前进程对应的 mfn-bridge 可执行文件（Windows 走 .old 改名迁移）。
func ReplaceBinary(newBinaryPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, evalErr := filepath.EvalSymlinks(exe); evalErr == nil && resolved != "" {
		exe = resolved
	}
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return errors.New("Windows 正在运行中的可执行文件无法直接覆盖，请关闭后使用安装脚本升级")
		}
		if err := copyFile(newBinaryPath, exe, 0o755); err != nil {
			_ = os.Rename(old, exe)
			return err
		}
		return nil
	}
	tmp := filepath.Join(filepath.Dir(exe), fmt.Sprintf(".mfn-bridge.new.%d", os.Getpid()))
	if err := copyFile(newBinaryPath, tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func downloadFile(ctx context.Context, targetURL, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载升级包失败: HTTP %d", resp.StatusCode)
	}
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(resp.Body, maxArtifactBytes+1))
	if err != nil {
		return err
	}
	if n > maxArtifactBytes {
		return errors.New("升级包体积超过 128MB 安全上限")
	}
	return nil
}

func extractBinaryFromTarGz(archivePath, destDir string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("解压 gzip 失败: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("读取 tar 归档失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if base != "mfn-bridge" {
			continue
		}
		outPath := filepath.Join(destDir, "mfn-bridge.extracted")
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return "", err
		}
		n, copyErr := io.Copy(out, io.LimitReader(tr, maxArtifactBytes+1))
		closeErr := out.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if n > maxArtifactBytes {
			return "", errors.New("解压后的二进制体积超过安全上限")
		}
		return outPath, nil
	}
	return "", errors.New("压缩包中未找到 mfn-bridge 可执行文件")
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
