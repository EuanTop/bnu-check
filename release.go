//go:build ignore

// Run with go run release.go from the source directory.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Keep standalone builds independent of TeX. In the combined workspace the
// sibling class is authoritative for both the binary and the archive names.
func syncTemplateVersion() string {
	const cache = "BNUThesis.version"
	versionFile, err := os.ReadFile(cache)
	must(err)
	saved := strings.TrimSpace(string(versionFile))
	cls, err := os.ReadFile(filepath.Join("..", "BNUThesis", "bnuthesis.cls"))
	if os.IsNotExist(err) {
		if !regexp.MustCompile("^[0-9]+[.][0-9]+[.][0-9]+$").MatchString(saved) {
			panic("BNUThesis.version 中的模板版本号无效")
		}
		return saved
	}
	must(err)
	match := regexp.MustCompile("\\\\ProvidesClass\\{bnuthesis\\}\\s*\\[[0-9/]+\\s+([0-9]+[.][0-9]+[.][0-9]+)\\s").FindSubmatch(cls)
	if len(match) < 2 {
		panic("无法读取 bnuthesis.cls 中的模板版本号")
	}
	v := string(match[1])
	if saved != v {
		must(os.WriteFile(cache, []byte(v+"\n"), 0644))
	}
	return v
}
func main() {
	version := syncTemplateVersion()
	out := "dist"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	must(os.MkdirAll(out, 0755))
	var hashes bytes.Buffer
	work, err := os.MkdirTemp("", "bnu-release-")
	must(err)
	defer os.RemoveAll(work)
	for _, system := range []string{"darwin", "linux", "windows"} {
		name := "bnu-check"
		if system == "windows" {
			name += ".exe"
		}
		platform := system
		if system == "darwin" {
			platform = "macos"
		}
		for _, arch := range []string{"arm64", "amd64"} {
			dest := filepath.Join(work, name)
			cmd := exec.Command("go", "build", "-mod=readonly", "-tags", "pdfium_experimental", "-buildvcs=false", "-trimpath", "-ldflags", "-s -w", "-o", dest, ".")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+arch)
			cmd.Stderr = os.Stderr
			must(cmd.Run())
			bin, err := os.ReadFile(dest)
			must(err)
			label := arch
			if arch == "amd64" {
				label = "x64"
			}
			filename := fmt.Sprintf("bnu-check-%s-%s-%s.zip", version, platform, label)
			var blob bytes.Buffer
			zw := zip.NewWriter(&blob)
			head := &zip.FileHeader{Name: name, Method: zip.Deflate}
			head.SetMode(0755)
			head.SetModTime(time.Unix(946684800, 0).UTC())
			w, err := zw.CreateHeader(head)
			must(err)
			_, err = w.Write(bin)
			must(err)
			must(zw.Close())
			must(os.WriteFile(filepath.Join(out, filename), blob.Bytes(), 0644))
			fmt.Fprintf(&hashes, "%x  %s\n", sha256.Sum256(blob.Bytes()), filename)
			fmt.Printf("%s  %.1f MiB\n", filename, float64(blob.Len())/(1<<20))
		}
	}
	must(os.WriteFile(filepath.Join(out, "SHA256SUMS.txt"), hashes.Bytes(), 0644))
}
