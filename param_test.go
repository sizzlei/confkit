package confkit_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sizzlei/confkit"
)

const testParamYAML = `Param:
  - ConfigId: database
    Conf:
      Host: db.example.internal
      Port: 3306
      Schemas:
        - orders
        - billing
  - ConfigId: server
    Conf:
      Listen: ":8080"
`

func TestParse(t *testing.T) {
	p, err := confkit.Parse([]byte(testParamYAML))
	if err != nil {
		t.Fatalf("Parse 오류: %v", err)
	}
	if cl := p.Conflist(); !reflect.DeepEqual(cl, []string{"database", "server"}) {
		t.Errorf("Conflist = %v", cl)
	}

	// yaml 은 정수를 int 로 읽습니다. 사용처가 .(int) 로 단언하므로 바뀌면 안 됩니다.
	db := p.Keyload("database")
	if db["Host"] != "db.example.internal" || db["Port"] != 3306 {
		t.Errorf("Keyload(database) = %#v", db)
	}
	if s := confkit.InterfaceToSlice(db["Schemas"]); !reflect.DeepEqual(s, []string{"orders", "billing"}) {
		t.Errorf("InterfaceToSlice(Schemas) = %v", s)
	}
}

func TestParseEmpty(t *testing.T) {
	for _, in := range []string{"", "  \n\t\n"} {
		p, err := confkit.Parse([]byte(in))
		if err != nil {
			t.Errorf("Parse(%q) 오류: %v", in, err)
		}
		if len(p.Param) != 0 {
			t.Errorf("Parse(%q) = %#v, 빈 Param 이어야 합니다", in, p)
		}
	}
}

func TestParseNoParam(t *testing.T) {
	cases := map[string]string{
		"다른 형식":    "Host: db.example.internal\n",
		"최상위 키 오타": "Params:\n  - ConfigId: a\n",
		"빈 목록":     "Param: []\n",
		"주석만":      "# 아직 비어 있음\n",
	}
	for name, in := range cases {
		_, err := confkit.Parse([]byte(in))
		if !errors.Is(err, confkit.ErrNoParam) {
			t.Errorf("%s: err = %v, ErrNoParam 이어야 합니다", name, err)
		}
	}
}

func TestParseInvalidYAML(t *testing.T) {
	_, err := confkit.Parse([]byte("Param: [\n"))
	if err == nil {
		t.Fatal("깨진 YAML 인데 오류가 없습니다")
	}
	if errors.Is(err, confkit.ErrNoParam) {
		t.Errorf("깨진 YAML 은 ErrNoParam 이 아니어야 합니다: %v", err)
	}
	if !strings.Contains(err.Error(), "YAML 해석 실패") {
		t.Errorf("오류 문구 = %v", err)
	}
}

func TestKeyload(t *testing.T) {
	p := confkit.Param{Param: []confkit.Conf{
		{ConfId: "app", Conf: map[string]interface{}{"Mode": "first"}},
		{ConfId: "other", Conf: map[string]interface{}{"Mode": "other"}},
		{ConfId: "app", Conf: map[string]interface{}{"Mode": "last"}},
	}}

	// 같은 ConfigId 는 마지막 섹션이 이깁니다.
	if got := p.Keyload("app"); got["Mode"] != "last" {
		t.Errorf("Keyload(app) = %v", got)
	}

	// 없는 섹션은 nil 입니다.
	if got := p.Keyload("missing"); got != nil {
		t.Errorf("Keyload(missing) = %v, nil 이어야 합니다", got)
	}

	// 복사본이 아니라 원본 map 입니다.
	p.Keyload("other")["Mode"] = "changed"
	if p.Param[1].Conf["Mode"] != "changed" {
		t.Errorf("Keyload 는 원본 map 을 돌려줘야 합니다")
	}
}

func TestKeyloadLastNilConf(t *testing.T) {
	// confloader 와 같이 마지막 일치 섹션의 Conf 가 비어 있으면 앞 섹션이 아니라 nil 입니다.
	p := confkit.Param{Param: []confkit.Conf{
		{ConfId: "app", Conf: map[string]interface{}{"Mode": "first"}},
		{ConfId: "app"},
	}}
	if got := p.Keyload("app"); got != nil {
		t.Errorf("Keyload(app) = %v, nil 이어야 합니다", got)
	}
}

func TestConflist(t *testing.T) {
	p := confkit.Param{Param: []confkit.Conf{{ConfId: "b"}, {ConfId: "a"}, {ConfId: "b"}}}
	if cl := p.Conflist(); !reflect.DeepEqual(cl, []string{"b", "a", "b"}) {
		t.Errorf("Conflist = %v", cl)
	}
	if cl := (confkit.Param{}).Conflist(); cl != nil {
		t.Errorf("빈 Param 의 Conflist = %#v, nil 이어야 합니다", cl)
	}
}

func TestInterfaceToSlicePanics(t *testing.T) {
	cases := map[string]interface{}{
		"목록 아님":  "orders",
		"문자열 아님": []interface{}{"orders", 1},
		"nil":    nil,
	}
	for name, in := range cases {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: confloader 와 같이 panic 해야 합니다", name)
				}
			}()
			confkit.InterfaceToSlice(in)
		}()
	}
}
