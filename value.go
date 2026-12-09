package confkit

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Value 는 접근자로 꺼낸 값입니다. Check 로 검사한 뒤 Required · Default · Get 중 하나로 끝냅니다.
//
//	n := sec.Int("Workers").Check(confkit.Between(1, 64)).Default(4)
//
// 타입이 맞지 않거나 검사에 실패하면 Reader 에 오류를 남기고, 끝내는 메서드는 제로값(Default 는 def)을 돌려줍니다.
type Value[T any] struct {
	sec     *Section
	path    string
	val     T
	present bool
	failed  bool
}

// Check 는 값이 있을 때 fns 를 차례로 적용하고, 첫 실패만 오류로 남깁니다. 값이 없으면 검사하지 않습니다.
func (v Value[T]) Check(fns ...func(T) error) Value[T] {
	if !v.present || v.failed {
		return v
	}
	for _, fn := range fns {
		if err := fn(v.val); err != nil {
			v.sec.r.record(v.path, err)
			v.failed = true
			return v
		}
	}
	return v
}

// Required 는 값을 돌려줍니다. 값이 없으면 "필수 값이 비어 있습니다" 오류를 남깁니다
// (섹션이 Required 인데 없으면 섹션 오류만 남기고 생략).
func (v Value[T]) Required() T {
	var zero T
	if v.failed {
		return zero
	}
	if !v.present {
		if !v.sec.absentRequired() {
			v.sec.r.record(v.path, errors.New("필수 값이 비어 있습니다"))
		}
		return zero
	}
	return v.val
}

// Default 는 값을 돌려줍니다. 값이 없거나 타입 · 검사에 실패했으면 def 입니다.
func (v Value[T]) Default(def T) T {
	if v.failed || !v.present {
		return def
	}
	return v.val
}

// Get 은 값과 값이 있는지를 돌려줍니다. 타입 · 검사에 실패했으면 (제로값, false) 입니다.
func (v Value[T]) Get() (T, bool) {
	if v.failed || !v.present {
		var zero T
		return zero, false
	}
	return v.val, true
}

// Clock 은 하루 안의 시각(24시간제)입니다.
type Clock struct {
	Hour   int
	Minute int
}

// String 은 "HH:MM" 입니다.
func (c Clock) String() string {
	return fmt.Sprintf("%02d:%02d", c.Hour, c.Minute)
}

// Minutes 는 0시부터 지난 분입니다.
func (c Clock) Minutes() int {
	return c.Hour*60 + c.Minute
}

// String 은 문자열 값입니다. 앞뒤 공백을 지우며 빈 문자열은 "없음"입니다. 문자열이 아니면 오류입니다.
// aliases 는 같은 값의 다른 키 이름이며 앞 이름부터 찾습니다(Int 등 다른 접근자도 같음).
func (s *Section) String(key string, aliases ...string) Value[string] {
	return get(s, key, aliases, toString)
}

// ID 는 식별자 값입니다. 따옴표 없이 적어 정수로 읽힌 값도 문자열로 바꿔 받습니다.
// 앞자리 0 이 의미 있는 값(계정 번호 등)은 정수로 읽히면 0 이 사라지므로 String 으로 받으세요.
func (s *Section) ID(key string, aliases ...string) Value[string] {
	return get(s, key, aliases, toID)
}

// Int 는 정수 값입니다. 따옴표로 감싼 숫자 문자열도 받고, 소수부가 있으면 오류입니다(잘라서 받지 않음).
func (s *Section) Int(key string, aliases ...string) Value[int] {
	return get(s, key, aliases, toInt)
}

// Bool 은 불리언 값입니다. true · false 와 문자열 "true" · "false"(대소문자 무시)만 받습니다.
// 그 밖의 값은 false 로 넘기지 않고 오류입니다(오타가 안전 장치 해제로 이어지지 않도록).
func (s *Section) Bool(key string, aliases ...string) Value[bool] {
	return get(s, key, aliases, toBool)
}

// Duration 은 기간 값입니다("30s" · "5m" · "1h30m", time.ParseDuration 형식). 단위 없는 숫자는 오류입니다.
func (s *Section) Duration(key string, aliases ...string) Value[time.Duration] {
	return get(s, key, aliases, toDuration)
}

// Clock 은 시각 값입니다("HH:MM", 24시간제).
func (s *Section) Clock(key string, aliases ...string) Value[Clock] {
	return get(s, key, aliases, toClock)
}

// Strings 는 문자열 목록 값입니다. 항목의 앞뒤 공백을 지우며 빈 목록은 "없음"입니다.
// 목록이 아니거나, 문자열이 아니거나 비어 있는 항목이 있으면 오류입니다(경로에 [i]).
func (s *Section) Strings(key string, aliases ...string) Value[[]string] {
	return get(s, key, aliases, toStrings)
}

// Ints 는 정수 목록 값입니다. 항목은 Int 와 같은 규칙(숫자 문자열 허용, 소수부는 오류)이며 빈 목록은 "없음"입니다.
// 목록이 아니거나, 정수가 아니거나 비어 있는 항목이 있으면 오류입니다(경로에 [i]).
// 빈 목록과 키 없음을 구분해야 하면 Has 를 함께 쓰세요.
func (s *Section) Ints(key string, aliases ...string) Value[[]int] {
	return get(s, key, aliases, toInts)
}

// get 은 key 를 찾아 conv 로 바꾼 Value 를 만듭니다. conv 의 두 번째 값은 "있음" 입니다(빈 문자열 · 빈 목록은 false).
func get[T any](s *Section, key string, aliases []string, conv func(interface{}) (T, bool, error)) Value[T] {
	path, _, raw, ok := s.lookup(key, aliases)
	v := Value[T]{sec: s, path: path}
	if !ok {
		return v
	}

	val, present, err := conv(raw)
	if err != nil {
		s.r.record(path, err)
		v.failed = true
		return v
	}
	v.val, v.present = val, present
	return v
}

func toString(raw interface{}) (string, bool, error) {
	s, ok := raw.(string)
	if !ok {
		return "", false, notString(raw)
	}
	s = strings.TrimSpace(s)
	return s, s != "", nil
}

// notString 은 문자열 자리에 다른 타입이 온 오류입니다. 숫자는 따옴표가 빠진 경우가 대부분이라 그렇게 안내합니다
// (따옴표 없이 적은 숫자는 앞자리 0 이 사라질 수 있음).
func notString(raw interface{}) error {
	switch raw.(type) {
	case int, int64, uint64, float64:
		return fmt.Errorf("따옴표로 감싼 문자열이어야 합니다(실제: %T)", raw)
	}
	return fmt.Errorf("문자열이어야 합니다(실제: %T)", raw)
}

func toID(raw interface{}) (string, bool, error) {
	switch t := raw.(type) {
	case string:
		s := strings.TrimSpace(t)
		return s, s != "", nil
	case int, int64, uint64, float64:
		n, err := toInteger(t)
		if err != nil {
			return "", false, err
		}
		return strconv.FormatInt(n, 10), true, nil
	}
	return "", false, fmt.Errorf("문자열 또는 정수여야 합니다(실제: %T)", raw)
}

func toInt(raw interface{}) (int, bool, error) {
	if s, ok := raw.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, false, nil
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, false, errors.New("정수여야 합니다(숫자가 아닌 문자열)")
		}
		return n, true, nil
	}

	n, err := toInteger(raw)
	if err != nil {
		return 0, false, err
	}
	if n < math.MinInt || n > math.MaxInt {
		return 0, false, fmt.Errorf("정수 범위를 벗어났습니다(실제: %d)", n)
	}
	return int(n), true, nil
}

// toInteger 는 YAML · JSON 이 읽은 숫자를 int64 로 바꿉니다. 소수부가 있으면 오류입니다.
func toInteger(raw interface{}) (int64, error) {
	switch t := raw.(type) {
	case int:
		return int64(t), nil
	case int64:
		return t, nil
	case uint64:
		if t > math.MaxInt64 {
			return 0, fmt.Errorf("정수 범위를 벗어났습니다(실제: %d)", t)
		}
		return int64(t), nil
	case float64:
		if t != math.Trunc(t) || math.IsInf(t, 0) {
			return 0, fmt.Errorf("정수여야 합니다(소수부가 있음: %v)", t)
		}
		if t < math.MinInt64 || t >= math.MaxInt64 {
			return 0, fmt.Errorf("정수 범위를 벗어났습니다(실제: %v)", t)
		}
		return int64(t), nil
	}
	return 0, fmt.Errorf("정수여야 합니다(실제: %T)", raw)
}

func toBool(raw interface{}) (bool, bool, error) {
	switch t := raw.(type) {
	case bool:
		return t, true, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true":
			return true, true, nil
		case "false":
			return false, true, nil
		case "":
			return false, false, nil
		}
		return false, false, errors.New("true 또는 false 여야 합니다")
	}
	return false, false, fmt.Errorf("true 또는 false 여야 합니다(실제: %T)", raw)
}

func toDuration(raw interface{}) (time.Duration, bool, error) {
	s, ok := raw.(string)
	if !ok {
		return 0, false, fmt.Errorf(`기간 문자열이어야 합니다(예: "30m" · "1h", 실제: %T)`, raw)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, false, errors.New(`기간 형식이 아닙니다(예: "30m" · "1h")`)
	}
	return d, true, nil
}

func toClock(raw interface{}) (Clock, bool, error) {
	s, ok := raw.(string)
	if !ok {
		return Clock{}, false, fmt.Errorf(`"HH:MM" 형식 문자열이어야 합니다(실제: %T)`, raw)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return Clock{}, false, nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return Clock{}, false, errors.New(`"HH:MM" 형식이어야 합니다(24시간제)`)
	}
	return Clock{Hour: t.Hour(), Minute: t.Minute()}, true, nil
}

func toStrings(raw interface{}) ([]string, bool, error) {
	var items []interface{}
	switch t := raw.(type) {
	case []interface{}:
		items = t
	case []string:
		items = make([]interface{}, len(t))
		for i, s := range t {
			items[i] = s
		}
	default:
		return nil, false, fmt.Errorf("목록이어야 합니다(실제: %T)", raw)
	}
	if len(items) == 0 {
		return nil, false, nil
	}

	out := make([]string, 0, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, false, &itemError{index: i, err: notString(item)}
		}
		if s = strings.TrimSpace(s); s == "" {
			return nil, false, &itemError{index: i, err: errors.New("빈 문자열입니다")}
		}
		out = append(out, s)
	}
	return out, true, nil
}

func toInts(raw interface{}) ([]int, bool, error) {
	var items []interface{}
	switch t := raw.(type) {
	case []interface{}:
		items = t
	case []int:
		items = make([]interface{}, len(t))
		for i, n := range t {
			items[i] = n
		}
	default:
		return nil, false, fmt.Errorf("목록이어야 합니다(실제: %T)", raw)
	}
	if len(items) == 0 {
		return nil, false, nil
	}

	out := make([]int, 0, len(items))
	for i, item := range items {
		n, present, err := toInt(item)
		if err != nil {
			return nil, false, &itemError{index: i, err: err}
		}
		if !present {
			return nil, false, &itemError{index: i, err: errors.New("빈 문자열입니다")}
		}
		out = append(out, n)
	}
	return out, true, nil
}
