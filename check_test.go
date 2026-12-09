package confkit_test

import (
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/sizzlei/confkit"
)

func TestRangeChecks(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string // 비면 통과
	}{
		{name: "Min 통과", err: confkit.Min(1)(1)},
		{name: "Min 실패", err: confkit.Min(1)(0), want: "1 이상이어야 합니다(실제: 0)"},
		{name: "Max 통과", err: confkit.Max(10)(10)},
		{name: "Max 실패", err: confkit.Max(10)(11), want: "10 이하여야 합니다(실제: 11)"},
		{name: "Between 통과", err: confkit.Between(7, 30)(7)},
		{name: "Between 실패", err: confkit.Between(7, 30)(31), want: "7~30 범위여야 합니다(실제: 31)"},
		{name: "Duration Min 실패", err: confkit.Min(time.Minute)(30 * time.Second), want: "1m0s 이상이어야 합니다(실제: 30s)"},
		{name: "Duration Between 통과", err: confkit.Between(time.Minute, time.Hour)(time.Hour)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want == "" {
				if tc.err != nil {
					t.Errorf("통과해야 합니다: %v", tc.err)
				}
				return
			}
			if tc.err == nil || tc.err.Error() != tc.want {
				t.Errorf("err = %v, %q 이어야 합니다", tc.err, tc.want)
			}
		})
	}
}

func TestOneOf(t *testing.T) {
	check := confkit.OneOf("on", "dry_run", "off")
	if err := check("off"); err != nil {
		t.Errorf("통과해야 합니다: %v", err)
	}
	if err := check("ON"); err == nil || err.Error() != "on · dry_run · off 중 하나여야 합니다" {
		t.Errorf("err = %v", err)
	}
	if err := confkit.OneOf(1, 2)(3); err == nil || err.Error() != "1 · 2 중 하나여야 합니다" {
		t.Errorf("정수 OneOf err = %v", err)
	}
}

func TestMatch(t *testing.T) {
	re := regexp.MustCompile(`^\d{4}$`)
	if err := confkit.Match(re, "4자리 숫자")("0123"); err != nil {
		t.Errorf("통과해야 합니다: %v", err)
	}
	if err := confkit.Match(re, "4자리 숫자")("12"); err == nil || err.Error() != "형식이 올바르지 않습니다(4자리 숫자)" {
		t.Errorf("err = %v", err)
	}
	if err := confkit.Match(re, "")("12"); err == nil || err.Error() != `형식이 올바르지 않습니다(^\d{4}$)` {
		t.Errorf("설명이 없으면 정규식을 보여 줘야 합니다: %v", err)
	}
}

func TestEachAndUnique(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Codes: ["0123", "12"]
      Dups: ["a", "b", "a"]
      Good: ["0001", "0002"]
      Days: [7, 90, 3]
      DupDays: [7, 3, "7"]
      GoodDays: [7, 3, 1]
`)
	s := r.Section("S")
	four := confkit.Match(regexp.MustCompile(`^\d{4}$`), "4자리 숫자")

	s.Strings("Codes").Check(confkit.Each(four)).Get()
	s.Strings("Dups").Check(confkit.Unique).Get()
	good := s.Strings("Good").Check(confkit.Each(four), confkit.Unique).Required()

	// 정수 목록에도 같은 함수를 씁니다. 범위 검사(Between)는 untyped 상수에서 int 로 추론됩니다.
	s.Ints("Days").Check(confkit.Each(confkit.Between(0, 60))).Get()
	s.Ints("DupDays").Check(confkit.Unique).Get()
	goodDays := s.Ints("GoodDays").Check(confkit.Each(confkit.Between(0, 60)), confkit.Unique).Required()

	want := []string{
		"S.Codes[1]: 형식이 올바르지 않습니다(4자리 숫자)",
		"S.Dups[2]: [0] 과 같은 값입니다",
		"S.Days[1]: 0~60 범위여야 합니다(실제: 90)",
		"S.DupDays[2]: [0] 과 같은 값입니다",
	}
	if got := errorLines(r.Err()); !reflect.DeepEqual(got, want) {
		t.Errorf("오류\n got: %q\nwant: %q", got, want)
	}
	if !reflect.DeepEqual(good, []string{"0001", "0002"}) {
		t.Errorf("Good = %v", good)
	}
	if !reflect.DeepEqual(goodDays, []int{7, 3, 1}) {
		t.Errorf("GoodDays = %v", goodDays)
	}
}
