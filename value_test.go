package confkit_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sizzlei/confkit"
)

// one 은 섹션 S 에 키 K 하나(값 raw)만 있는 설정의 Reader · Section 입니다.
func one(raw interface{}) (*confkit.Reader, *confkit.Section) {
	r := confkit.NewReader(confkit.Param{Param: []confkit.Conf{
		{ConfId: "S", Conf: map[string]interface{}{"K": raw}},
	}})
	return r, r.Section("S")
}

// accessorCase 는 접근자 하나의 입력 · 기대 결과입니다. errHas 가 비면 오류가 없어야 합니다.
type accessorCase struct {
	name    string
	raw     interface{}
	want    interface{}
	present bool
	errHas  string
}

func runAccessor(t *testing.T, cases []accessorCase, read func(*confkit.Section) (interface{}, bool)) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, s := one(tc.raw)
			got, present := read(s)
			err := r.Err()

			if tc.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errHas) {
					t.Fatalf("오류에 %q 가 있어야 합니다: %v", tc.errHas, err)
				}
				if !strings.HasPrefix(err.Error(), "S.K") {
					t.Errorf("오류 경로가 S.K 로 시작해야 합니다: %v", err)
				}
				if present {
					t.Errorf("오류인데 값이 있다고 나왔습니다: %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("오류가 없어야 합니다: %v", err)
			}
			if present != tc.present {
				t.Fatalf("있음 = %v, %v 이어야 합니다", present, tc.present)
			}
			if present && !reflect.DeepEqual(got, tc.want) {
				t.Errorf("값 = %#v, %#v 이어야 합니다", got, tc.want)
			}
		})
	}
}

func TestString(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "앞뒤 공백 정리", raw: "  hello ", want: "hello", present: true},
		{name: "빈 문자열은 없음", raw: "", present: false},
		{name: "공백뿐이면 없음", raw: "   ", present: false},
		{name: "숫자는 따옴표 안내", raw: 3306, errHas: "따옴표로 감싼 문자열이어야 합니다(실제: int)"},
		{name: "bool 은 오류", raw: true, errHas: "문자열이어야 합니다(실제: bool)"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.String("K").Get() })
}

func TestID(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "문자열", raw: " PRJ-1 ", want: "PRJ-1", present: true},
		{name: "정수", raw: 21963, want: "21963", present: true},
		{name: "int64", raw: int64(5), want: "5", present: true},
		{name: "소수부 없는 float64", raw: float64(7), want: "7", present: true},
		{name: "소수부 있는 float64", raw: 1.5, errHas: "소수부"},
		{name: "bool 은 오류", raw: true, errHas: "문자열 또는 정수여야 합니다"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.ID("K").Get() })
}

func TestInt(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "int", raw: 3, want: 3, present: true},
		{name: "int64", raw: int64(4), want: 4, present: true},
		{name: "소수부 없는 float64", raw: float64(5), want: 5, present: true},
		{name: "숫자 문자열", raw: " 12 ", want: 12, present: true},
		{name: "빈 문자열은 없음", raw: "", present: false},
		{name: "숫자 아닌 문자열", raw: "twelve", errHas: "숫자가 아닌 문자열"},
		{name: "소수부는 잘라 받지 않음", raw: 1.5, errHas: "소수부"},
		{name: "bool 은 오류", raw: true, errHas: "정수여야 합니다(실제: bool)"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.Int("K").Get() })
}

func TestBool(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "true", raw: true, want: true, present: true},
		{name: "false", raw: false, want: false, present: true},
		{name: "문자열 TRUE", raw: "TRUE", want: true, present: true},
		{name: "문자열 false 공백", raw: " false ", want: false, present: true},
		{name: "빈 문자열은 없음", raw: "", present: false},
		{name: "yes 는 오류", raw: "yes", errHas: "true 또는 false"},
		{name: "1 은 오류", raw: 1, errHas: "true 또는 false 여야 합니다(실제: int)"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.Bool("K").Get() })
}

func TestDuration(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "90s", raw: "90s", want: 90 * time.Second, present: true},
		{name: "1h30m", raw: " 1h30m ", want: 90 * time.Minute, present: true},
		{name: "빈 문자열은 없음", raw: "", present: false},
		{name: "단위 없는 숫자", raw: 30, errHas: "기간 문자열이어야 합니다"},
		{name: "형식 오류", raw: "soon", errHas: "기간 형식이 아닙니다"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.Duration("K").Get() })
}

func TestClock(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "03:00", raw: "03:00", want: confkit.Clock{Hour: 3}, present: true},
		{name: "23:59", raw: "23:59", want: confkit.Clock{Hour: 23, Minute: 59}, present: true},
		{name: "빈 문자열은 없음", raw: "", present: false},
		{name: "25:00", raw: "25:00", errHas: `"HH:MM" 형식이어야 합니다`},
		{name: "숫자", raw: 300, errHas: `"HH:MM" 형식 문자열이어야 합니다`},
	}, func(s *confkit.Section) (interface{}, bool) { return s.Clock("K").Get() })

	c := confkit.Clock{Hour: 3, Minute: 5}
	if c.String() != "03:05" || c.Minutes() != 185 {
		t.Errorf("Clock = %s / %d", c.String(), c.Minutes())
	}
}

func TestStrings(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "항목 공백 정리", raw: []interface{}{" a ", "b"}, want: []string{"a", "b"}, present: true},
		{name: "[]string", raw: []string{"x"}, want: []string{"x"}, present: true},
		{name: "빈 목록은 없음", raw: []interface{}{}, present: false},
		{name: "목록 아님", raw: "a,b", errHas: "목록이어야 합니다(실제: string)"},
		{name: "숫자 항목은 따옴표 안내", raw: []interface{}{"a", 1}, errHas: "S.K[1]: 따옴표로 감싼 문자열이어야 합니다(실제: int)"},
		{name: "문자열 아닌 항목", raw: []interface{}{"a", true}, errHas: "S.K[1]: 문자열이어야 합니다(실제: bool)"},
		{name: "빈 항목", raw: []interface{}{"a", " "}, errHas: "S.K[1]: 빈 문자열입니다"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.Strings("K").Get() })
}

func TestInts(t *testing.T) {
	runAccessor(t, []accessorCase{
		{name: "정수 항목", raw: []interface{}{7, 3, 1}, want: []int{7, 3, 1}, present: true},
		{name: "int64 · uint64 · 소수부 없는 float64", raw: []interface{}{int64(4), uint64(5), float64(6)}, want: []int{4, 5, 6}, present: true},
		{name: "숫자 문자열 · 공백 정리", raw: []interface{}{"14", " 2 "}, want: []int{14, 2}, present: true},
		{name: "[]int", raw: []int{9}, want: []int{9}, present: true},
		{name: "빈 목록은 없음", raw: []interface{}{}, present: false},
		{name: "목록 아님", raw: "7,3,1", errHas: "S.K: 목록이어야 합니다(실제: string)"},
		{name: "정수 하나는 목록 아님", raw: 7, errHas: "S.K: 목록이어야 합니다(실제: int)"},
		{name: "소수부 있는 항목", raw: []interface{}{1, 1.5}, errHas: "S.K[1]: 정수여야 합니다(소수부가 있음: 1.5)"},
		{name: "숫자 아닌 문자열 항목", raw: []interface{}{1, "x"}, errHas: "S.K[1]: 정수여야 합니다(숫자가 아닌 문자열)"},
		{name: "빈 문자열 항목", raw: []interface{}{1, " "}, errHas: "S.K[1]: 빈 문자열입니다"},
		{name: "null 항목", raw: []interface{}{1, nil}, errHas: "S.K[1]: 정수여야 합니다(실제: <nil>)"},
		{name: "bool 항목", raw: []interface{}{true}, errHas: "S.K[0]: 정수여야 합니다(실제: bool)"},
	}, func(s *confkit.Section) (interface{}, bool) { return s.Ints("K").Get() })

	t.Run("빈 목록은 Default 가 이김", func(t *testing.T) {
		r, s := one([]interface{}{})
		if got := s.Ints("K").Default([]int{7, 3, 1}); !reflect.DeepEqual(got, []int{7, 3, 1}) {
			t.Errorf("got = %v", got)
		}
		if err := r.Err(); err != nil {
			t.Errorf("err = %v", err)
		}
	})
}

func TestYAMLTypes(t *testing.T) {
	p, err := confkit.Parse([]byte(`Param:
  - ConfigId: S
    Conf:
      Port: 3306
      Quoted: "8080"
      Ratio: 1.5
      Enabled: true
      Interval: 5m
      RunAt: "04:30"
      Hosts: [a, b]
      Project: 21963
      Days: [7, 3, 1]
      Mixed: ["14", 1]
`))
	if err != nil {
		t.Fatal(err)
	}
	r := confkit.NewReader(p)
	s := r.Section("S")

	if v := s.Int("Port").Required(); v != 3306 {
		t.Errorf("Port = %d", v)
	}
	if v := s.Int("Quoted").Required(); v != 8080 {
		t.Errorf("Quoted = %d", v)
	}
	if v := s.Bool("Enabled").Required(); !v {
		t.Errorf("Enabled = %v", v)
	}
	if v := s.Duration("Interval").Required(); v != 5*time.Minute {
		t.Errorf("Interval = %v", v)
	}
	if v := s.Clock("RunAt").Required(); v != (confkit.Clock{Hour: 4, Minute: 30}) {
		t.Errorf("RunAt = %v", v)
	}
	if v := s.Strings("Hosts").Required(); !reflect.DeepEqual(v, []string{"a", "b"}) {
		t.Errorf("Hosts = %v", v)
	}
	if v := s.ID("Project").Required(); v != "21963" {
		t.Errorf("Project = %q", v)
	}
	if v := s.Ints("Days").Required(); !reflect.DeepEqual(v, []int{7, 3, 1}) {
		t.Errorf("Days = %v", v)
	}
	if v := s.Ints("Mixed").Required(); !reflect.DeepEqual(v, []int{14, 1}) {
		t.Errorf("Mixed = %v", v)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("오류가 없어야 합니다: %v", err)
	}

	// YAML 이 float 로 읽은 1.5 는 정수로 잘라 받지 않습니다.
	s.Int("Ratio").Get()
	if err := r.Err(); err == nil || !strings.Contains(err.Error(), "S.Ratio: 정수여야 합니다(소수부가 있음: 1.5)") {
		t.Errorf("err = %v", err)
	}
}

func TestValueChain(t *testing.T) {
	t.Run("Check 는 차례로 · 첫 실패만", func(t *testing.T) {
		r, s := one(0)
		got := s.Int("K").Check(confkit.Min(1), confkit.Max(-5)).Default(7)
		if got != 7 {
			t.Errorf("실패하면 Default 값이어야 합니다: %d", got)
		}
		errs := joined(r.Err())
		if len(errs) != 1 || errs[0].Error() != "S.K: 1 이상이어야 합니다(실제: 0)" {
			t.Errorf("오류 = %v", errs)
		}
	})

	t.Run("값이 없으면 Check 하지 않음", func(t *testing.T) {
		r, s := one(nil)
		got := s.Int("K").Check(func(int) error {
			t.Fatal("값이 없는데 검사를 했습니다")
			return nil
		}).Default(3)
		if got != 3 || r.Err() != nil {
			t.Errorf("got = %d, err = %v", got, r.Err())
		}
	})

	t.Run("Required 는 없으면 오류", func(t *testing.T) {
		r, s := one("x")
		if got := s.String("Missing").Required(); got != "" {
			t.Errorf("got = %q", got)
		}
		if err := r.Err(); err == nil || err.Error() != "S.Missing: 필수 값이 비어 있습니다" {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("Get 은 실패면 false", func(t *testing.T) {
		_, s := one("abc")
		if v, ok := s.Int("K").Get(); ok || v != 0 {
			t.Errorf("Get = %d, %v", v, ok)
		}
	})

	t.Run("타입 오류 뒤 Required 는 오류를 더 남기지 않음", func(t *testing.T) {
		r, s := one(true)
		s.Int("K").Required()
		if errs := joined(r.Err()); len(errs) != 1 {
			t.Errorf("오류 = %v", errs)
		}
	})
}

func TestKeyAliases(t *testing.T) {
	r := confkit.NewReader(confkit.Param{Param: []confkit.Conf{
		{ConfId: "S", Conf: map[string]interface{}{"Channel_Id": "c-legacy"}},
		{ConfId: "Both", Conf: map[string]interface{}{"ChannelId": "c-new", "Channel_Id": "c-legacy"}},
		{ConfId: "Bad", Conf: map[string]interface{}{"Channel_Id": 3}},
	}})

	if got := r.Section("S").String("ChannelId", "Channel_Id").Required(); got != "c-legacy" {
		t.Errorf("별칭으로 찾아야 합니다: %q", got)
	}
	if got := r.Section("Both").String("ChannelId", "Channel_Id").Required(); got != "c-new" {
		t.Errorf("앞 이름이 우선이어야 합니다: %q", got)
	}
	r.Section("Bad").String("ChannelId", "Channel_Id").Get()

	if err := r.Err(); err == nil || err.Error() != "Bad.Channel_Id: 따옴표로 감싼 문자열이어야 합니다(실제: int)" {
		t.Errorf("오류 경로는 찾은 키여야 합니다: %v", err)
	}
	if w := r.Warnings(); len(w) != 0 {
		t.Errorf("별칭은 모르는 키가 아닙니다: %v", w)
	}
}

// joined 는 errors.Join 결과를 낱개 오류로 풉니다.
func joined(err error) []error {
	if err == nil {
		return nil
	}
	if u, ok := err.(interface{ Unwrap() []error }); ok {
		return u.Unwrap()
	}
	return []error{err}
}
