package confkit_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sizzlei/confkit"
)

func writeFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFile(t *testing.T) {
	p, err := confkit.LoadFile(writeFile(t, testParamYAML))
	if err != nil {
		t.Fatalf("LoadFile 오류: %v", err)
	}

	want, err := confkit.Parse([]byte(testParamYAML))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("Parse 결과와 다릅니다\nLoadFile: %#v\nParse   : %#v", p, want)
	}
}

func TestLoadFileMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yml")

	_, err := confkit.LoadFile(path)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("없는 파일은 fs.ErrNotExist 여야 합니다: %v", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("오류에 경로가 없습니다: %v", err)
	}
}

func TestLoadFileNoParam(t *testing.T) {
	path := writeFile(t, "Host: db.example.internal\n")

	_, err := confkit.LoadFile(path)
	if !errors.Is(err, confkit.ErrNoParam) {
		t.Fatalf("err = %v, ErrNoParam 이어야 합니다", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("오류에 경로가 없습니다: %v", err)
	}
}
