package deploy_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCompanionVersionStamp(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "run", "-ldflags=-X douyin/internal/companiond.Version=1.2.3-test", "../cmd/mydouyin-companion", "-version")
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "1.2.3-test" {
		t.Fatalf("stamped companion -version = %q, err = %v", out, err)
	}
}

type dockerStage struct {
	from         string
	instructions []string
}

func parseDockerfile(t *testing.T, raw string) (preamble []string, stages []dockerStage) {
	t.Helper()
	var logical []string
	var buf strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasSuffix(trimmed, `\`) {
			buf.WriteString(strings.TrimSpace(strings.TrimSuffix(trimmed, `\`)))
			buf.WriteByte(' ')
			continue
		}
		buf.WriteString(trimmed)
		logical = append(logical, strings.TrimSpace(buf.String()))
		buf.Reset()
	}
	if buf.Len() > 0 {
		logical = append(logical, strings.TrimSpace(buf.String()))
	}

	for _, inst := range logical {
		upper := strings.ToUpper(inst)
		if strings.HasPrefix(upper, "FROM ") {
			stages = append(stages, dockerStage{from: inst})
			continue
		}
		if len(stages) == 0 {
			preamble = append(preamble, inst)
		} else {
			stages[len(stages)-1].instructions = append(stages[len(stages)-1].instructions, inst)
		}
	}
	return preamble, stages
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestDockerfileInvariants(t *testing.T) {
	goMod := readRepoFile(t, filepath.Join("..", "go.mod"))
	goVerMatch := regexp.MustCompile(`(?m)^go\s+(\d+\.\d+)`).FindStringSubmatch(goMod)
	if len(goVerMatch) < 2 {
		t.Fatalf("could not parse Go version from ../go.mod")
	}
	wantGoSeries := goVerMatch[1]

	dockerfile := readRepoFile(t, filepath.Join("..", "Dockerfile"))
	preamble, stages := parseDockerfile(t, dockerfile)
	if len(stages) < 2 {
		t.Fatalf("Dockerfile must use multi-stage build (got %d stages)", len(stages))
	}

	preambleJoined := strings.Join(preamble, "\n")
	if !strings.Contains(preambleJoined, "ARG GO_IMAGE=golang:"+wantGoSeries) {
		t.Errorf("Dockerfile GO_IMAGE default must match go.mod series %s (got preamble: %s)", wantGoSeries, preambleJoined)
	}
	if !strings.Contains(preambleJoined, "ARG RUNTIME_IMAGE=eclipse-temurin:21-jre") {
		t.Errorf("Dockerfile RUNTIME_IMAGE must default to eclipse-temurin:21-jre* for TVBox T3 engine")
	}

	builder := stages[0]
	if !strings.Contains(builder.from, "--platform=$BUILDPLATFORM") {
		t.Errorf("builder stage FROM must pin --platform=$BUILDPLATFORM for multi-arch cross-builds: %s", builder.from)
	}
	var (
		builtCompanion bool
		hasGoProxyArg  bool
		hasGoProxyEnv  bool
	)
	for _, inst := range builder.instructions {
		if strings.HasPrefix(strings.ToUpper(inst), "ARG ") && strings.Contains(inst, "GOPROXY=") {
			hasGoProxyArg = true
		}
		if strings.HasPrefix(strings.ToUpper(inst), "ENV ") && strings.Contains(inst, "GOPROXY=") {
			hasGoProxyEnv = true
		}
		if strings.HasPrefix(strings.ToUpper(inst), "RUN ") && strings.Contains(inst, "go build") {
			if !strings.Contains(inst, "CGO_ENABLED=0") {
				t.Errorf("builder go build must enforce CGO_ENABLED=0: %s", inst)
			}
			if !strings.Contains(inst, "TARGETOS") || !strings.Contains(inst, "TARGETARCH") {
				t.Errorf("builder go build must forward TARGETOS and TARGETARCH for linux/amd64 and linux/arm64: %s", inst)
			}
			if !strings.Contains(inst, "./cmd/mydouyin-companion") {
				t.Errorf("builder go build must target ./cmd/mydouyin-companion: %s", inst)
			}
			builtCompanion = true
		}
	}
	if !builtCompanion {
		t.Errorf("builder stage missing `go build` for ./cmd/mydouyin-companion")
	}
	if !hasGoProxyArg || !hasGoProxyEnv {
		t.Errorf("builder stage must expose ARG GOPROXY and ENV GOPROXY for Mainland China mirror builds")
	}

	runtimeStage := stages[len(stages)-1]
	var (
		lastUser       string
		hasAptMirror   bool
		hasDataVolume  bool
		hasHealthcheck bool
		hasEntrypoint  bool
		exposedPorts   = map[string]bool{}
		envLines       []string
	)
	for _, inst := range runtimeStage.instructions {
		fields := strings.Fields(inst)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "ARG":
			if strings.Contains(inst, "APT_MIRROR=") {
				hasAptMirror = true
			}
		case "USER":
			if len(fields) >= 2 {
				lastUser = fields[1]
			}
		case "VOLUME":
			if strings.Contains(inst, "/data") {
				hasDataVolume = true
			}
		case "EXPOSE":
			for _, p := range fields[1:] {
				exposedPorts[p] = true
			}
		case "ENV":
			envLines = append(envLines, inst)
		case "HEALTHCHECK":
			if strings.Contains(inst, "127.0.0.1:43221/healthz") || strings.Contains(inst, "localhost:43221/healthz") {
				hasHealthcheck = true
			}
		case "ENTRYPOINT":
			if strings.Contains(inst, "/usr/local/bin/mydouyin-companion") {
				hasEntrypoint = true
			}
		}
	}

	if !hasAptMirror {
		t.Errorf("runtime stage must expose ARG APT_MIRROR for Mainland China mirror builds")
	}
	if lastUser == "" {
		t.Fatalf("runtime stage missing USER instruction")
	}
	userPrincipal := strings.Split(lastUser, ":")[0]
	if userPrincipal == "root" || userPrincipal == "0" {
		t.Errorf("runtime stage USER must be non-root, got %q", lastUser)
	}
	if !hasDataVolume {
		t.Errorf("runtime stage must declare VOLUME for /data")
	}
	for _, wantPort := range []string{"43220/tcp", "43219/udp", "43221/tcp"} {
		if !exposedPorts[wantPort] {
			t.Errorf("runtime stage missing EXPOSE %s (got %v)", wantPort, exposedPorts)
		}
	}
	envJoined := strings.Join(envLines, " ")
	for _, wantEnv := range []string{
		"MYDOUYIN_DATA_DIR=/data",
		// #954: a compose `user:` UID with no passwd entry gets HOME=/ otherwise.
		"HOME=/data",
		"MYDOUYIN_COMPANION_PORT=43220",
		"MYDOUYIN_ADMIN_ADDR=0.0.0.0:43221",
	} {
		if !strings.Contains(envJoined, wantEnv) {
			t.Errorf("runtime stage ENV missing %q (got %q)", wantEnv, envJoined)
		}
	}
	if !hasHealthcheck {
		t.Errorf("runtime stage missing HEALTHCHECK probing http://127.0.0.1:43221/healthz")
	}
	if !hasEntrypoint {
		t.Errorf("runtime stage missing ENTRYPOINT [\"/usr/local/bin/mydouyin-companion\"]")
	}
}

func TestDockerignoreInvariants(t *testing.T) {
	raw := readRepoFile(t, filepath.Join("..", ".dockerignore"))
	var patterns []string
	for _, line := range strings.Split(raw, "\n") {
		p := strings.TrimSpace(line)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		p = strings.TrimSuffix(p, "/")
		patterns = append(patterns, p)
	}

	required := []string{
		".git",
		".github",
		".alma",
		".artideck",
		".wrangler",
		"build.noindex",
		"tv",
		"docs",
		"ref",
		"testdata",
		"*.dmg",
		"*.exe",
		"*.apk",
		"*.tar.gz",
		"*.delta",
		"*.deb",
		"*.rpm",
	}
	for _, req := range required {
		if !slices.Contains(patterns, req) {
			t.Errorf(".dockerignore must exclude %q", req)
		}
		if slices.Contains(patterns, "!"+req) {
			t.Errorf(".dockerignore must not re-include %q", req)
		}
	}

	mustKeep := []string{"cmd", "internal", "go.mod", "go.sum"}
	for _, keep := range mustKeep {
		if slices.Contains(patterns, keep) {
			t.Errorf(".dockerignore must not exclude Go build input %q", keep)
		}
	}
}

func TestDockerComposeAndGuideInvariants(t *testing.T) {
	composeRaw := readRepoFile(t, filepath.Join("..", "docker-compose.yml"))
	var activeLines []string
	for _, line := range strings.Split(composeRaw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.Index(trimmed, " #"); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
		activeLines = append(activeLines, trimmed)
	}
	active := strings.Join(activeLines, "\n")

	for _, needle := range []string{
		"image: ghcr.io/margbug01/mydouyin-companion:latest",
		"43220:43220/tcp",
		"43219:43219/udp",
		"43221:43221/tcp",
		"./data:/data",
		"MYDOUYIN_ADMIN_TOKEN",
		"MYDOUYIN_SERVER_NAME",
		"restart: unless-stopped",
	} {
		if !strings.Contains(active, needle) {
			t.Errorf("docker-compose.yml active config missing %q", needle)
		}
	}
	for _, commentHint := range []string{
		"ghcr.nju.edu.cn/margbug01/mydouyin-companion:latest",
		"GOPROXY: https://goproxy.cn,direct",
		"APT_MIRROR:",
		"127.0.0.1:43221:43221",
		"network_mode: host",
	} {
		if !strings.Contains(composeRaw, commentHint) {
			t.Errorf("docker-compose.yml must document %q", commentHint)
		}
	}

	guide := readRepoFile(t, "README.md")
	for _, topic := range []string{
		"docker compose pull",
		"docker compose up -d",
		"docker run",
		"ghcr.io/margbug01/mydouyin-companion:latest",
		"ghcr.nju.edu.cn/margbug01/mydouyin-companion:latest",
		"https://mydouyin.pages.dev/mydouyin/install-companion.sh",
		"openjdk-21-jre-headless",
		"GOPROXY=https://goproxy.cn,direct",
		"APT_MIRROR=mirrors.tuna.tsinghua.edu.cn",
		"MYDOUYIN_ADMIN_TOKEN",
		"/data/admin-token",
		"43220",
		"43219",
		"43221",
		"JRE 21",
		"手动输入地址",
	} {
		if !strings.Contains(guide, topic) {
			t.Errorf("deploy/README.md missing required operational guidance for %q", topic)
		}
	}
}

func TestCompanionDockerWorkflowInvariants(t *testing.T) {
	wf := readRepoFile(t, filepath.Join("..", ".github", "workflows", "companion-docker.yml"))
	for _, needle := range []string{
		"packages: write",
		`tags:`,
		`"v*"`,
		"cmd/mydouyin-companion/**",
		"linux/amd64,linux/arm64",
		"ghcr.io/margbug01/mydouyin-companion",
		"org.opencontainers.image.source=https://github.com/margbug01/MyDouyin",
		"docker/setup-qemu-action@",
		"docker/setup-buildx-action@",
		"docker/build-push-action@",
	} {
		if !strings.Contains(wf, needle) {
			t.Errorf(".github/workflows/companion-docker.yml missing %q", needle)
		}
	}
}

func TestPublishCompanionLinuxDryRunAndInstaller(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test requires POSIX sh and bash")
	}
	goEnvVal := func(key string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if b, err := exec.Command("go", "env", key).Output(); err == nil {
			return strings.TrimSpace(string(b))
		}
		return ""
	}
	gomodcache := goEnvVal("GOMODCACHE")
	gocache := goEnvVal("GOCACHE")
	gopath := goEnvVal("GOPATH")

	t.Setenv("HOME", t.TempDir())
	if gomodcache != "" {
		t.Setenv("GOMODCACHE", gomodcache)
	}
	if gocache != "" {
		t.Setenv("GOCACHE", gocache)
	}
	if gopath != "" {
		t.Setenv("GOPATH", gopath)
	}
	outDir := t.TempDir()

	cmd := exec.Command("bash", filepath.Join("..", "scripts", "publish-companion-linux.sh"),
		"--version", "0.9.9-test",
		"--dry-run",
		"--out", outDir,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("publish-companion-linux.sh --dry-run failed: %v\n%s", err, out)
	}
	outText := string(out)
	if !strings.Contains(outText, "[dry-run] R2 put") || !strings.Contains(outText, "[dry-run] GitHub Release v0.9.9-test") {
		t.Fatalf("unexpected dry-run output:\n%s", outText)
	}

	var manifest struct {
		Version  string `json:"version"`
		Packages map[string]struct {
			URL    string `json:"url"`
			SHA256 string `json:"sha256"`
		} `json:"packages"`
	}
	rawManifest, err := os.ReadFile(filepath.Join(outDir, "companion-latest.json"))
	if err != nil {
		t.Fatalf("read companion-latest.json: %v", err)
	}
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		t.Fatalf("parse companion-latest.json: %v", err)
	}
	if manifest.Version != "0.9.9-test" {
		t.Fatalf("manifest version = %q, want 0.9.9-test", manifest.Version)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		key := "linux-" + arch
		pkg, ok := manifest.Packages[key]
		if !ok {
			t.Fatalf("manifest missing %s", key)
		}
		tarPath := filepath.Join(outDir, "mydouyin-companion-0.9.9-test-"+key+".tar.gz")
		rawTar, err := os.ReadFile(tarPath)
		if err != nil {
			t.Fatalf("read %s: %v", tarPath, err)
		}
		sum := sha256.Sum256(rawTar)
		if pkg.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("%s sha256 mismatch: manifest=%s actual=%x", key, pkg.SHA256, sum)
		}
	}

	installerPath := filepath.Join(outDir, "install-companion.sh")
	if synOut, err := exec.Command("sh", "-n", installerPath).CombinedOutput(); err != nil {
		t.Fatalf("install-companion.sh POSIX sh syntax check failed: %v\n%s", err, synOut)
	}

	// Execute generated install-companion.sh end-to-end against a local mirror server
	// (no systemd, isolated temp bin/data paths) to verify manifest parsing, SHA-256
	// checking, extraction, and atomic installation.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/companion-latest.json":
			rewritten := strings.ReplaceAll(string(rawManifest), "https://mydouyin.pages.dev/mydouyin", "http://"+r.Host)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(rewritten))
		default:
			name := filepath.Base(r.URL.Path)
			http.ServeFile(w, r, filepath.Join(outDir, name))
		}
	}))
	defer srv.Close()

	installRoot := t.TempDir()
	binTarget := filepath.Join(installRoot, "bin", "mydouyin-companion")
	dataTarget := filepath.Join(installRoot, "data")
	instCmd := exec.Command("sh", installerPath)
	instCmd.Env = append(os.Environ(),
		"MYDOUYIN_OS=Linux",
		"MYDOUYIN_ARCH=aarch64",
		"MYDOUYIN_BASE_URL="+srv.URL,
		"MYDOUYIN_FALLBACK_URL=",
		"MYDOUYIN_INSTALL_BIN="+binTarget,
		"MYDOUYIN_DATA_DIR="+dataTarget,
		"MYDOUYIN_NO_SYSTEMD=1",
	)
	instOut, err := instCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install-companion.sh execution failed: %v\n%s", err, instOut)
	}
	fi, err := os.Stat(binTarget)
	if err != nil || fi.Size() == 0 || fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary invalid: stat=%v err=%v", fi, err)
	}
	if _, err := os.Stat(dataTarget); err != nil {
		t.Fatalf("data dir not created: %v", err)
	}
	if !strings.Contains(string(instOut), "SHA-256 verified") || !strings.Contains(string(instOut), "admin-token") {
		t.Fatalf("installer output missing expected status:\n%s", instOut)
	}
}

func TestDocsDirectoryHasNoMarkdownAdditions(t *testing.T) {
	docsDir := filepath.Join("..", "docs")
	err := filepath.WalkDir(docsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			t.Errorf("docs/ is deployed directly to Cloudflare Pages and must not contain markdown files: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ../docs: %v", err)
	}

	if _, err := exec.LookPath("git"); err == nil {
		if _, statErr := os.Stat(filepath.Join("..", ".git")); statErr == nil {
			out, gitErr := exec.Command("git", "-C", "..", "status", "--porcelain", "--untracked-files=all", "--", "docs").Output()
			if gitErr != nil {
				t.Fatalf("git status docs: %v", gitErr)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if strings.HasSuffix(strings.ToLower(line), ".md") {
					t.Errorf("untracked or modified markdown file in docs/: %s", line)
				}
			}
		}
	}
}
