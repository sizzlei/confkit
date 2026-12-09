package confkit

import (
	"fmt"
	"regexp"
	"strings"
)

// Number 는 Min · Max · Between 으로 범위를 검사할 수 있는 타입입니다(time.Duration 포함).
type Number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 |
		~float32 | ~float64
}

// Min 은 값이 lo 이상인지 검사합니다.
//
//	sec.Int("Workers").Check(confkit.Min(1))
//	sec.Duration("Interval").Check(confkit.Min(time.Minute))
func Min[T Number](lo T) func(T) error {
	return func(v T) error {
		if v < lo {
			return fmt.Errorf("%v 이상이어야 합니다(실제: %v)", lo, v)
		}
		return nil
	}
}

// Max 는 값이 hi 이하인지 검사합니다.
func Max[T Number](hi T) func(T) error {
	return func(v T) error {
		if v > hi {
			return fmt.Errorf("%v 이하여야 합니다(실제: %v)", hi, v)
		}
		return nil
	}
}

// Between 은 값이 lo 이상 hi 이하인지 검사합니다.
func Between[T Number](lo, hi T) func(T) error {
	return func(v T) error {
		if v < lo || v > hi {
			return fmt.Errorf("%v~%v 범위여야 합니다(실제: %v)", lo, hi, v)
		}
		return nil
	}
}

// OneOf 는 값이 vals 중 하나인지 검사합니다. 오류에는 허용 값만 보여 주고 실제 값은 넣지 않습니다.
func OneOf[T comparable](vals ...T) func(T) error {
	return func(v T) error {
		for _, ok := range vals {
			if v == ok {
				return nil
			}
		}
		shown := make([]string, len(vals))
		for i, ok := range vals {
			shown[i] = fmt.Sprint(ok)
		}
		return fmt.Errorf("%s 중 하나여야 합니다", strings.Join(shown, " · "))
	}
}

// Match 는 문자열이 re 와 맞는지 검사합니다. want 는 오류에 보여 줄 기대 형식 설명이며, 비면 정규식을 보여 줍니다.
// 실제 값은 오류에 넣지 않습니다.
func Match(re *regexp.Regexp, want string) func(string) error {
	if want == "" {
		want = re.String()
	}
	return func(v string) error {
		if !re.MatchString(v) {
			return fmt.Errorf("형식이 올바르지 않습니다(%s)", want)
		}
		return nil
	}
}

// Each 는 목록(Strings · Ints)의 항목마다 fn 을 적용합니다. 실패하면 경로에 항목 번호([i])가 붙습니다.
//
//	sec.Strings("Hosts").Check(confkit.Each(confkit.Match(hostRe, "호스트 이름")))
//	sec.Ints("Remind_Days").Check(confkit.Each(confkit.Between(0, 60)))
func Each[T any](fn func(T) error) func([]T) error {
	return func(vals []T) error {
		for i, v := range vals {
			if err := fn(v); err != nil {
				return &itemError{index: i, err: err}
			}
		}
		return nil
	}
}

// Unique 는 목록(Strings · Ints)에 같은 값이 두 번 이상 있는지 검사합니다. 두 번째로 나온 항목 번호를 오류 경로에 붙입니다.
func Unique[T comparable](vals []T) error {
	seen := make(map[T]int, len(vals))
	for i, v := range vals {
		if first, dup := seen[v]; dup {
			return &itemError{index: i, err: fmt.Errorf("[%d] 과 같은 값입니다", first)}
		}
		seen[v] = i
	}
	return nil
}
