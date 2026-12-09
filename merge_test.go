package confkit_test

import (
	"reflect"
	"testing"

	"github.com/sizzlei/confkit"
)

func conf(id string, kv ...interface{}) confkit.Conf {
	c := confkit.Conf{ConfId: id}
	if len(kv) > 0 {
		c.Conf = make(map[string]interface{}, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			c.Conf[kv[i].(string)] = kv[i+1]
		}
	}
	return c
}

func param(cs ...confkit.Conf) confkit.Param {
	return confkit.Param{Param: cs}
}

func TestMergeTwoLayers(t *testing.T) {
	base := param(conf("A", "K", "base-a"), conf("B", "K", "base-b"), conf("C", "K", "base-c"))
	over := param(conf("B", "K", "over-b"), conf("D", "K", "over-d"))

	got, overrides := confkit.Merge(base, over)

	if cl := got.Conflist(); !reflect.DeepEqual(cl, []string{"A", "B", "C", "D"}) {
		t.Errorf("섹션 순서 = %v", cl)
	}
	want := map[string]string{"A": "base-a", "B": "over-b", "C": "base-c", "D": "over-d"}
	for id, v := range want {
		if got.Keyload(id)["K"] != v {
			t.Errorf("%s.K = %v, %q 이어야 합니다", id, got.Keyload(id)["K"], v)
		}
	}
	if wantO := []confkit.Override{{Section: "B", Layer: 1, Prev: 0}}; !reflect.DeepEqual(overrides, wantO) {
		t.Errorf("Override = %+v", overrides)
	}
}

func TestMergeWholeSectionReplaced(t *testing.T) {
	// 키 단위로 섞지 않습니다. 뒤 섹션에 없는 키는 앞 섹션 것이 남지 않습니다.
	got, _ := confkit.Merge(
		param(conf("S", "Token", "t", "Channel", "c")),
		param(conf("S", "Token", "t2")),
	)
	if s := got.Keyload("S"); !reflect.DeepEqual(s, map[string]interface{}{"Token": "t2"}) {
		t.Errorf("S = %v", s)
	}

	// 이름만 있고 키가 없는 섹션도 그대로 이깁니다.
	got, overrides := confkit.Merge(param(conf("S", "K", 1)), param(conf("S")))
	if got.Keyload("S") != nil || len(overrides) != 1 {
		t.Errorf("S = %v, Override = %+v", got.Keyload("S"), overrides)
	}
}

func TestMergeThreeLayers(t *testing.T) {
	got, overrides := confkit.Merge(
		param(conf("A", "K", 0), conf("B", "K", 0)),
		param(conf("A", "K", 1)),
		param(conf("A", "K", 2), conf("B", "K", 2)),
	)
	if got.Keyload("A")["K"] != 2 || got.Keyload("B")["K"] != 2 {
		t.Errorf("A = %v, B = %v", got.Keyload("A"), got.Keyload("B"))
	}
	want := []confkit.Override{
		{Section: "A", Layer: 1, Prev: 0},
		{Section: "A", Layer: 2, Prev: 1},
		{Section: "B", Layer: 2, Prev: 0},
	}
	if !reflect.DeepEqual(overrides, want) {
		t.Errorf("Override\n got: %+v\nwant: %+v", overrides, want)
	}
}

func TestMergeDuplicateInLayer(t *testing.T) {
	got, overrides := confkit.Merge(
		param(conf("S", "K", "first"), conf("S", "K", "second")),
		param(conf("T", "K", "x"), conf("S", "K", "over"), conf("S", "K", "over-last")),
	)
	if got.Keyload("S")["K"] != "over-last" {
		t.Errorf("S.K = %v", got.Keyload("S")["K"])
	}
	if len(got.Param) != 2 {
		t.Errorf("섹션 이름당 하나여야 합니다: %v", got.Conflist())
	}
	// 레이어 사이 덮어쓰기만 한 번 보고합니다.
	if want := []confkit.Override{{Section: "S", Layer: 1, Prev: 0}}; !reflect.DeepEqual(overrides, want) {
		t.Errorf("Override = %+v", overrides)
	}
}

func TestMergeEmpty(t *testing.T) {
	got, overrides := confkit.Merge()
	if len(got.Param) != 0 || overrides != nil {
		t.Errorf("레이어 없음: %#v, %v", got, overrides)
	}

	got, overrides = confkit.Merge(confkit.Param{}, param(conf("A", "K", 1)), confkit.Param{})
	if !reflect.DeepEqual(got.Conflist(), []string{"A"}) || overrides != nil {
		t.Errorf("빈 레이어: %v, %v", got.Conflist(), overrides)
	}
}

func TestMergeEqualsConcatenation(t *testing.T) {
	layers := []confkit.Param{
		param(conf("A", "K", 1, "X", 1), conf("B", "K", 1), conf("A", "K", 2)),
		param(conf("C", "K", 3), conf("A", "K", 4, "Y", 1)),
		param(conf("B", "K", 5, "Z", 1), conf("D")),
	}
	var concat confkit.Param
	for _, l := range layers {
		concat.Param = append(concat.Param, l.Param...)
	}
	merged, _ := confkit.Merge(layers...)

	for _, id := range []string{"A", "B", "C", "D", "missing"} {
		if !reflect.DeepEqual(merged.Keyload(id), concat.Keyload(id)) {
			t.Errorf("Keyload(%s): 합친 결과 %v, 이어 붙인 결과 %v", id, merged.Keyload(id), concat.Keyload(id))
		}
	}

	warnings := func(p confkit.Param) []string {
		r := confkit.NewReader(p)
		r.Section("A").Int("K").Get()
		r.Section("B").Int("K").Get()
		return r.Warnings()
	}
	if w1, w2 := warnings(merged), warnings(concat); !reflect.DeepEqual(w1, w2) {
		t.Errorf("Reader 경고\n합친 결과  : %q\n이어 붙인 결과: %q", w1, w2)
	}
}
