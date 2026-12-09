package confkit_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sizzlei/confkit"
)

func readerFor(t *testing.T, yaml string) *confkit.Reader {
	t.Helper()
	p, err := confkit.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return confkit.NewReader(p)
}

func errorLines(err error) []string {
	var out []string
	for _, e := range joined(err) {
		out = append(out, e.Error())
	}
	return out
}

func TestSectionMissing(t *testing.T) {
	r := readerFor(t, "Param:\n  - ConfigId: Present\n    Conf:\n      K: v\n")

	req := r.Section("Required").Required()
	if req.Exists() {
		t.Error("없는 섹션인데 Exists 입니다")
	}
	req.String("A").Required()
	req.Int("B").Required()
	req.Sub("Nested").Required().String("C").Required()

	opt := r.Section("Optional")
	if got := opt.Int("Workers").Default(4); got != 4 {
		t.Errorf("없는 섹션의 값은 Default 여야 합니다: %d", got)
	}
	opt.String("Token").Required()

	want := []string{
		"Required: 필수 섹션이 없습니다",
		"Optional.Token: 필수 값이 비어 있습니다",
	}
	if got := errorLines(r.Err()); !reflect.DeepEqual(got, want) {
		t.Errorf("오류\n got: %q\nwant: %q", got, want)
	}
}

func TestSectionAliases(t *testing.T) {
	r := readerFor(t, "Param:\n  - ConfigId: legacy\n    Conf:\n      K: v\n")

	s := r.Section("current", "legacy")
	if !s.Exists() || s.Name() != "legacy" || s.Path() != "legacy" {
		t.Errorf("별칭으로 찾아야 합니다: exists=%v name=%q path=%q", s.Exists(), s.Name(), s.Path())
	}
	if got := s.String("K").Required(); got != "v" {
		t.Errorf("K = %q", got)
	}
	if r.Section("current", "legacy") != s {
		t.Error("같은 섹션은 같은 Section 이어야 합니다")
	}
	if w := r.Warnings(); len(w) != 0 {
		t.Errorf("경고가 없어야 합니다: %v", w)
	}
}

func TestSectionDuplicateLastWins(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      K: first
      OnlyInFirst: 1
  - ConfigId: S
    Conf:
      K: last
      OnlyInLast: 1
`)
	if got := r.Section("S").String("K").Required(); got != "last" {
		t.Errorf("마지막 섹션을 읽어야 합니다: %q", got)
	}
	want := []string{"S 에 모르는 키 OnlyInLast — 읽지 않습니다(오타인지 확인하세요)"}
	if got := r.Warnings(); !reflect.DeepEqual(got, want) {
		t.Errorf("경고\n got: %q\nwant: %q", got, want)
	}
}

func TestEmptySectionExists(t *testing.T) {
	r := readerFor(t, "Param:\n  - ConfigId: Empty\n")
	s := r.Section("Empty").Required()
	if !s.Exists() || r.Err() != nil {
		t.Errorf("키 없는 섹션도 있는 것입니다: exists=%v err=%v", s.Exists(), r.Err())
	}
}

func TestErrorsAccumulate(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Port: abc
      Workers: 0
      Enabled: maybe
`)
	s := r.Section("S")
	s.Int("Port").Default(80)
	s.Int("Workers").Check(confkit.Min(1)).Default(4)
	s.Bool("Enabled").Default(false)
	s.String("Token").Required()
	s.Failf("Port", "Workers 와 함께 %s", "검사")
	s.Failf("", "섹션 단위 오류")
	r.Errorf("전역 오류 %d", 1)

	want := []string{
		"S.Port: 정수여야 합니다(숫자가 아닌 문자열)",
		"S.Workers: 1 이상이어야 합니다(실제: 0)",
		"S.Enabled: true 또는 false 여야 합니다",
		"S.Token: 필수 값이 비어 있습니다",
		"S.Port: Workers 와 함께 검사",
		"S: 섹션 단위 오류",
		"전역 오류 1",
	}
	if got := errorLines(r.Err()); !reflect.DeepEqual(got, want) {
		t.Errorf("오류\n got: %q\nwant: %q", got, want)
	}
}

func TestErrorsHideStringValues(t *testing.T) {
	const secret = "s3cr3t-value"
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Int: s3cr3t-value
      Bool: s3cr3t-value
      Duration: s3cr3t-value
      Clock: s3cr3t-value
      Enum: s3cr3t-value
      Pattern: s3cr3t-value
      List: [ok, s3cr3t-value]
`)
	s := r.Section("S")
	s.Int("Int").Get()
	s.Bool("Bool").Get()
	s.Duration("Duration").Get()
	s.Clock("Clock").Get()
	s.String("Enum").Check(confkit.OneOf("a", "b")).Get()
	s.String("Pattern").Check(confkit.Match(regexp.MustCompile(`^[a-z]+$`), "소문자")).Get()
	s.Strings("List").Check(confkit.Each(confkit.Match(regexp.MustCompile(`^[a-z]+$`), "소문자"))).Get()

	lines := errorLines(r.Err())
	if len(lines) != 7 {
		t.Fatalf("오류 7건이어야 합니다: %q", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, secret) {
			t.Errorf("오류에 문자열 값이 들어갔습니다: %s", l)
		}
	}
}

func TestWarnings(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: Server
    Conf:
      Listen: ":8080"
      Lisen: ":9090"
      Old_Key: 1
      Maybe: x
      Limits:
        Max: 10
        Extra: 1
      Routes:
        - Path: /a
          Bad: 1
        - Path: /b
  - ConfigId: Shared
    Conf:
      Anything: 1
  - ConfigId: Typo
    Conf:
      A: 1
`)
	r.KnownSections("Shared")
	s := r.Section("Server")
	s.String("Listen").Required()
	s.Retired("Old_Key", "더 이상 쓰지 않습니다")
	s.Known("Maybe")
	s.Sub("Limits").Int("Max").Required()
	routes, _ := s.MapList("Routes").Get()
	for _, rt := range routes {
		rt.String("Path").Required()
	}
	_ = s.Keys() // Keys 는 읽은 키로 기록하지 않습니다.
	r.Warnf("직접 남긴 경고 %d", 1)

	want := []string{
		"Server 에 모르는 키 Lisen — 읽지 않습니다(오타인지 확인하세요)",
		"Server.Old_Key 는 더 이상 쓰지 않습니다 — 지워 주세요",
		"Server.Limits 에 모르는 키 Extra — 읽지 않습니다(오타인지 확인하세요)",
		"Server.Routes[0] 에 모르는 키 Bad — 읽지 않습니다(오타인지 확인하세요)",
		"모르는 섹션 Typo — 읽지 않습니다(섹션 이름 대소문자를 확인하세요)",
		"직접 남긴 경고 1",
	}
	if got := r.Warnings(); !reflect.DeepEqual(got, want) {
		t.Errorf("경고\n got: %q\nwant: %q", got, want)
	}
	if err := r.Err(); err != nil {
		t.Errorf("오류가 없어야 합니다: %v", err)
	}
}

func TestSubAndKeys(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Policy:
        "b": 7
        "a": 30
`)
	policy := r.Section("S").Sub("Policy").Required()
	if !policy.Exists() || policy.Path() != "S.Policy" || policy.Name() != "Policy" {
		t.Fatalf("Sub: exists=%v path=%q name=%q", policy.Exists(), policy.Path(), policy.Name())
	}
	got := map[string]int{}
	for _, k := range policy.Keys() {
		got[k] = policy.Int(k).Check(confkit.Min(1)).Required()
	}
	if !reflect.DeepEqual(policy.Keys(), []string{"a", "b"}) || !reflect.DeepEqual(got, map[string]int{"a": 30, "b": 7}) {
		t.Errorf("Keys = %v, 값 = %v", policy.Keys(), got)
	}
	if r.Section("S").Sub("Policy") != policy {
		t.Error("같은 경로의 Sub 는 같은 Section 이어야 합니다")
	}
	if err, w := r.Err(), r.Warnings(); err != nil || len(w) != 0 {
		t.Errorf("err = %v, warnings = %v", err, w)
	}
}

func TestSubErrors(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      NotMap: 5
      NumericKey:
        012345678901: 7
      Routes:
        - Path: /a
        - just-a-string
`)
	s := r.Section("S")

	bad := s.Sub("NotMap").Required()
	if bad.Exists() {
		t.Error("map 이 아니면 Exists 가 아니어야 합니다")
	}
	bad.Int("X").Required() // 이미 오류를 남긴 섹션이라 더 남기지 않습니다.

	s.Sub("NumericKey")
	if _, ok := s.MapList("Routes").Get(); ok {
		t.Error("항목이 map 이 아니면 실패여야 합니다")
	}
	s.Sub("Missing").Required()

	want := []string{
		"S.NotMap: map 이어야 합니다(실제: int)",
		`S.NumericKey: 키 12345678901 는 따옴표로 감싼 문자열이어야 합니다 — 숫자로 읽혀 앞자리 0 이 사라질 수 있습니다(예: "0123")`,
		"S.Routes[1]: map 이어야 합니다(실제: string)",
		"S.Missing: 필수 섹션이 없습니다",
	}
	if got := errorLines(r.Err()); !reflect.DeepEqual(got, want) {
		t.Errorf("오류\n got: %q\nwant: %q", got, want)
	}
}

func TestMapList(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Routes:
        - Path: /a
          Timeout: 5s
        - Path: /b
      Empty: []
      NotList: x
`)
	s := r.Section("S")
	routes := s.MapList("Routes").Required()
	if len(routes) != 2 || routes[1].Path() != "S.Routes[1]" {
		t.Fatalf("routes = %d, path = %q", len(routes), routes[1].Path())
	}
	if d := routes[0].Duration("Timeout").Default(time.Second); d != 5*time.Second {
		t.Errorf("Timeout = %v", d)
	}
	if d := routes[1].Duration("Timeout").Default(time.Second); d != time.Second {
		t.Errorf("Timeout 기본값 = %v", d)
	}
	for _, rt := range routes {
		rt.String("Path").Required()
	}
	if again, _ := s.MapList("Routes").Get(); again[0] != routes[0] {
		t.Error("같은 항목은 같은 Section 이어야 합니다")
	}

	s.MapList("Empty").Required()
	s.MapList("NotList").Get()

	want := []string{
		"S.Empty: 필수 값이 비어 있습니다",
		"S.NotList: 목록이어야 합니다(실제: string)",
	}
	if got := errorLines(r.Err()); !reflect.DeepEqual(got, want) {
		t.Errorf("오류\n got: %q\nwant: %q", got, want)
	}
}

func TestHas(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Null:
      Empty: ""
      EmptyList: []
      Value: 3
      Old_Name: x
      Other: 1
`)
	s := r.Section("S")

	cases := []struct {
		name    string
		key     string
		aliases []string
		want    bool
	}{
		{name: "없음", key: "Missing", want: false},
		{name: "null 은 없음", key: "Null", want: false},
		{name: "빈 문자열은 있음", key: "Empty", want: true},
		{name: "빈 목록은 있음", key: "EmptyList", want: true},
		{name: "값 있음", key: "Value", want: true},
		{name: "별칭", key: "New_Name", aliases: []string{"Old_Name"}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.Has(tc.key, tc.aliases...); got != tc.want {
				t.Errorf("Has(%q) = %v, %v 이어야 합니다", tc.key, got, tc.want)
			}
		})
	}

	// Has 로 물어본 키(별칭 포함)는 읽은 키로 기록합니다. 값을 비운(null) 키도 오타 경고를 내지 않습니다.
	want := []string{"S 에 모르는 키 Other — 읽지 않습니다(오타인지 확인하세요)"}
	if got := r.Warnings(); !reflect.DeepEqual(got, want) {
		t.Errorf("경고\n got: %q\nwant: %q", got, want)
	}
	if err := r.Err(); err != nil {
		t.Errorf("Has 는 오류를 남기지 않습니다: %v", err)
	}
}

func TestHasThenRequired(t *testing.T) {
	r := readerFor(t, `Param:
  - ConfigId: S
    Conf:
      Run_Times: []
      Remind_Days: []
`)
	s := r.Section("S")

	// 적으면 비울 수 없고, 빼면 기본값
	runTimes := []string{"10:00"}
	if s.Has("Run_Times") {
		runTimes = s.Strings("Run_Times").Required()
	}
	// 빼면 기본값, 빈 목록은 "끔"
	remindDays := []int{7, 3, 1}
	if s.Has("Remind_Days") {
		remindDays, _ = s.Ints("Remind_Days").Get()
	}
	// 빼면 기본값
	retryDays := []int{1}
	if s.Has("Retry_Days") {
		retryDays = s.Ints("Retry_Days").Required()
	}

	if runTimes != nil || remindDays != nil || !reflect.DeepEqual(retryDays, []int{1}) {
		t.Errorf("runTimes = %v, remindDays = %v, retryDays = %v", runTimes, remindDays, retryDays)
	}
	if got, want := errorLines(r.Err()), []string{"S.Run_Times: 필수 값이 비어 있습니다"}; !reflect.DeepEqual(got, want) {
		t.Errorf("오류\n got: %q\nwant: %q", got, want)
	}
}

func TestNilValueIsAbsent(t *testing.T) {
	r := readerFor(t, "Param:\n  - ConfigId: S\n    Conf:\n      Empty:\n")
	if got := r.Section("S").String("Empty").Default("def"); got != "def" {
		t.Errorf("값을 비운 키는 없음이어야 합니다: %q", got)
	}
	if err := r.Err(); err != nil {
		t.Errorf("err = %v", err)
	}
}
