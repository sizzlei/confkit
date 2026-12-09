package confkit_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sizzlei/confkit"
)

// step 은 가짜 받기 함수의 응답 하나입니다.
type step struct {
	data    string
	version string
	err     error
}

// script 는 응답을 순서대로 돌려주는 가짜 받기 함수입니다. 끝나면 마지막 응답을 반복합니다.
type script struct {
	mu    sync.Mutex
	steps []step
	i     int
}

func (s *script) fetch(context.Context) (confkit.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.steps[s.i]
	if s.i < len(s.steps)-1 {
		s.i++
	}
	if st.err != nil {
		return confkit.Snapshot{}, st.err
	}
	return confkit.Snapshot{Data: []byte(st.data), Version: st.version}, nil
}

// countingParse 는 "bad" 로 시작하는 원문을 오류로, 나머지는 원문 그대로 값으로 돌려주며 호출 수를 셉니다.
func countingParse(calls *int32) confkit.ParseFunc[string] {
	return func(s confkit.Snapshot) (string, []string, error) {
		atomic.AddInt32(calls, 1)
		text := string(s.Data)
		if strings.HasPrefix(text, "bad") {
			return "", nil, errors.New("검사 실패: " + text)
		}
		return text, []string{"경고:" + text}, nil
	}
}

func TestHolderRefreshFlow(t *testing.T) {
	fetchErr := errors.New("받기 실패")
	sc := &script{steps: []step{
		{data: "A", version: "1"},
		{data: "A", version: "1"},
		{data: "bad-2", version: "2"},
		{data: "bad-2", version: "2"},
		{err: fetchErr},
		{data: "bad-2", version: "2"},
		{data: "B", version: "3"},
	}}
	var calls int32
	h := confkit.NewHolder(sc.fetch, countingParse(&calls))
	ctx := context.Background()

	if _, ok := h.Current(); ok {
		t.Fatal("받기 전에는 설정이 없어야 합니다")
	}

	type want struct {
		cur     string
		changed bool
		errHas  string
		calls   int32
		problem string
	}
	wants := []want{
		{cur: "A", changed: true, calls: 1},
		{cur: "A", changed: false, calls: 1},                                  // 같은 버전 → 해석 안 함
		{cur: "A", errHas: "검사 실패: bad-2", calls: 2, problem: "검사 실패: bad-2"}, // 잘못된 새 버전 → 이전 설정 유지
		{cur: "A", errHas: "검사 실패: bad-2", calls: 2, problem: "검사 실패: bad-2"}, // 같은 잘못된 버전 → 다시 해석 안 함
		{cur: "A", errHas: "받기 실패", calls: 2, problem: "받기 실패"},               // 받기 실패 → 이전 설정 유지
		{cur: "A", errHas: "검사 실패: bad-2", calls: 2, problem: "검사 실패: bad-2"}, // 받기 실패 뒤에도 같은 버전이면 해석 안 함
		{cur: "B", changed: true, calls: 3},                                   // 정상 새 버전 → 적용, 문제 비움
	}
	for i, w := range wants {
		cur, changed, err := h.Refresh(ctx)
		if cur != w.cur || changed != w.changed {
			t.Errorf("%d단계: cur=%q changed=%v, %q · %v 이어야 합니다", i+1, cur, changed, w.cur, w.changed)
		}
		if (w.errHas == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), w.errHas)) {
			t.Errorf("%d단계: err=%v, %q 이어야 합니다", i+1, err, w.errHas)
		}
		if got := atomic.LoadInt32(&calls); got != w.calls {
			t.Errorf("%d단계: 해석 %d번, %d번이어야 합니다", i+1, got, w.calls)
		}
		if p := h.Problem(); p != w.problem {
			t.Errorf("%d단계: Problem=%q, %q 이어야 합니다", i+1, p, w.problem)
		}
		if c, ok := h.Current(); !ok || c != w.cur {
			t.Errorf("%d단계: Current=%q,%v", i+1, c, ok)
		}
	}

	if w := h.Warnings(); !reflect.DeepEqual(w, []string{"경고:B"}) {
		t.Errorf("Warnings = %v", w)
	}
}

func TestHolderSameFetchErrorReturned(t *testing.T) {
	fetchErr := errors.New("받기 실패")
	h := confkit.NewHolder(func(context.Context) (confkit.Snapshot, error) {
		return confkit.Snapshot{}, fetchErr
	}, countingParse(new(int32)))

	_, _, err := h.Refresh(context.Background())
	if !errors.Is(err, fetchErr) {
		t.Errorf("받기 오류를 그대로 돌려줘야 합니다: %v", err)
	}
}

func TestHolderVersionByHash(t *testing.T) {
	sc := &script{steps: []step{{data: "A"}, {data: "A"}, {data: "B"}, {data: "A"}}}
	var calls int32
	h := confkit.NewHolder(sc.fetch, countingParse(&calls))

	wantCalls := []int32{1, 1, 2, 3}
	wantChanged := []bool{true, false, true, true}
	for i := range wantCalls {
		_, changed, err := h.Refresh(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := atomic.LoadInt32(&calls); got != wantCalls[i] || changed != wantChanged[i] {
			t.Errorf("%d번째: 해석 %d번 · changed=%v, %d번 · %v 이어야 합니다", i+1, got, changed, wantCalls[i], wantChanged[i])
		}
	}
}

func TestHolderWaitFirst(t *testing.T) {
	sc := &script{steps: []step{
		{err: errors.New("받기 실패")},
		{data: "bad-1", version: "1"},
		{data: "bad-1", version: "1"},
		{data: "A", version: "2"},
	}}
	h := confkit.NewHolder(sc.fetch, countingParse(new(int32)), confkit.WithWaitSchedule(time.Millisecond, 2*time.Millisecond))

	type wait struct {
		attempt int
		next    time.Duration
		problem string
	}
	var waits []wait
	cur, err := h.WaitFirst(context.Background(), func(attempt int, next time.Duration, problem string) {
		waits = append(waits, wait{attempt, next, problem})
	})
	if err != nil || cur != "A" {
		t.Fatalf("WaitFirst = %q, %v", cur, err)
	}
	want := []wait{
		{1, time.Millisecond, "받기 실패"},
		{2, 2 * time.Millisecond, "검사 실패: bad-1"},
		{3, 2 * time.Millisecond, "검사 실패: bad-1"}, // 간격이 끝나면 마지막 간격을 반복합니다.
	}
	if !reflect.DeepEqual(waits, want) {
		t.Errorf("onWait\n got: %+v\nwant: %+v", waits, want)
	}
	if h.Problem() != "" {
		t.Errorf("성공 뒤 Problem = %q", h.Problem())
	}
}

func TestHolderWaitFirstCanceled(t *testing.T) {
	h := confkit.NewHolder(func(context.Context) (confkit.Snapshot, error) {
		return confkit.Snapshot{}, errors.New("받기 실패")
	}, countingParse(new(int32)))

	ctx, cancel := context.WithCancel(context.Background())
	var firstNext time.Duration
	start := time.Now()
	_, err := h.WaitFirst(ctx, func(attempt int, next time.Duration, _ string) {
		firstNext = next
		cancel() // 기다리는 동안 종료 신호
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, context.Canceled 여야 합니다", err)
	}
	if firstNext != 5*time.Second {
		t.Errorf("기본 첫 간격 = %v, 5s 여야 합니다", firstNext)
	}
	if time.Since(start) > time.Second {
		t.Error("취소하면 바로 끝나야 합니다")
	}
}

func TestHolderWarningsCopy(t *testing.T) {
	h := confkit.NewHolder(func(context.Context) (confkit.Snapshot, error) {
		return confkit.Snapshot{Data: []byte("A")}, nil
	}, countingParse(new(int32)))
	if _, _, err := h.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := h.Warnings()
	w[0] = "바꿈"
	if got := h.Warnings(); got[0] != "경고:A" {
		t.Errorf("Warnings 는 복사본이어야 합니다: %v", got)
	}
}

func TestHolderConcurrent(t *testing.T) {
	var n int32
	h := confkit.NewHolder(func(context.Context) (confkit.Snapshot, error) {
		v := atomic.AddInt32(&n, 1) % 3
		return confkit.Snapshot{Data: []byte{byte('A' + v)}}, nil
	}, countingParse(new(int32)))

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_, _, _ = h.Refresh(context.Background())
				_, _ = h.Current()
				_ = h.Problem()
				_ = h.Warnings()
			}
		}()
	}
	wg.Wait()
	if _, ok := h.Current(); !ok {
		t.Error("설정이 있어야 합니다")
	}
}
