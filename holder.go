package confkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// Snapshot 은 받아 온 설정 원문과 버전입니다.
// Version 이 같으면 같은 설정으로 보고 다시 해석하지 않습니다. 비어 있으면 Data 의 sha256 으로 비교합니다.
type Snapshot struct {
	Data    []byte
	Version string
}

// key 는 버전 비교에 쓰는 값입니다. 지정한 버전과 해시가 우연히 같아지지 않도록 접두를 붙입니다.
func (s Snapshot) key() string {
	if s.Version != "" {
		return "v:" + s.Version
	}
	sum := sha256.Sum256(s.Data)
	return "h:" + hex.EncodeToString(sum[:])
}

// FetchFunc 은 설정 원문을 받아 옵니다(원격 API · 파일 등). 제한 시간은 FetchFunc 안에서 겁니다.
type FetchFunc func(ctx context.Context) (Snapshot, error)

// ParseFunc 은 받아 온 원문을 해석 · 검사해 설정 값과 경고를 돌려줍니다.
// 원문 말고 함께 쓰는 고정 입력(기동 때 읽은 설정 등)은 클로저에 담아 둡니다.
type ParseFunc[T any] func(s Snapshot) (T, []string, error)

// HolderOption 은 NewHolder 의 설정입니다.
type HolderOption func(*holderOptions)

type holderOptions struct {
	schedule []time.Duration
}

// defaultWaitSchedule 은 WaitFirst 의 기본 재시도 간격입니다.
// 함께 배포된 설정 서버가 늦게 뜨는 경우를 빨리 넘기고, 그 뒤로는 1분마다 다시 받습니다.
var defaultWaitSchedule = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute}

// WithWaitSchedule 은 WaitFirst 의 재시도 간격을 바꿉니다. 시도 횟수가 간격 수보다 많아지면 마지막 간격을 반복합니다.
func WithWaitSchedule(steps ...time.Duration) HolderOption {
	return func(o *holderOptions) {
		if len(steps) > 0 {
			o.schedule = append([]time.Duration(nil), steps...)
		}
	}
}

// Holder 는 지금 쓰는 설정과 마지막 받기 · 검사 문제를 보관합니다.
//
//   - 기동 때(WaitFirst): 맞는 설정을 받을 때까지 간격을 두고 다시 받습니다.
//   - 돌고 있을 때(Refresh): 다시 받아서 버전이 바뀌었을 때만 해석 · 적용합니다.
//     받지 못하거나 맞지 않으면 마지막으로 적용한 설정을 그대로 씁니다.
//
// 여러 고루틴에서 함께 써도 됩니다.
type Holder[T any] struct {
	fetch    FetchFunc
	parse    ParseFunc[T]
	schedule []time.Duration

	mu       sync.RWMutex
	cur      T
	hasCur   bool
	warnings []string
	seen     bool   // 한 번이라도 해석했는지
	lastKey  string // 마지막으로 해석한 버전(실패했어도) — 같으면 다시 해석하지 않음
	lastErr  error  // 그 버전의 해석 결과
	problem  string // 마지막 받기 · 해석 문제(정상이면 "")
}

// NewHolder 는 Holder 를 만듭니다. 설정은 아직 없으며 Refresh · WaitFirst 로 받습니다.
func NewHolder[T any](fetch FetchFunc, parse ParseFunc[T], opts ...HolderOption) *Holder[T] {
	o := holderOptions{schedule: defaultWaitSchedule}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return &Holder[T]{fetch: fetch, parse: parse, schedule: o.schedule}
}

// Refresh 는 설정을 다시 받습니다.
//   - 받기 실패: 지금 설정을 그대로 두고 그 오류를 돌려줍니다.
//   - 지난번에 해석한 버전과 같음: 다시 해석하지 않습니다. 그때 실패였으면 같은 오류를 다시 돌려줍니다.
//   - 새 버전: 해석해서 성공하면 적용하고 changed 가 true 입니다. 실패하면 지금 설정을 그대로 두고 오류를 돌려줍니다.
//
// cur 는 호출이 끝난 뒤 쓰는 설정입니다(아직 없으면 제로값).
func (h *Holder[T]) Refresh(ctx context.Context) (cur T, changed bool, err error) {
	snap, err := h.fetch(ctx)

	h.mu.Lock()
	defer h.mu.Unlock()

	if err != nil {
		h.problem = err.Error()
		return h.cur, false, err
	}

	key := snap.key()
	if h.seen && key == h.lastKey {
		if h.lastErr != nil {
			h.problem = h.lastErr.Error()
			return h.cur, false, h.lastErr
		}
		h.problem = ""
		return h.cur, false, nil
	}

	next, warnings, perr := h.parse(snap)
	h.seen, h.lastKey, h.lastErr = true, key, perr
	if perr != nil {
		h.problem = perr.Error()
		return h.cur, false, perr
	}
	h.cur, h.hasCur, h.warnings, h.problem = next, true, warnings, ""
	return next, true, nil
}

// WaitFirst 는 Refresh 가 성공할 때까지 간격(WithWaitSchedule)을 두고 다시 받습니다.
// onWait 는 실패할 때마다 시도 번호(1부터) · 다음 대기 시간 · 문제(Problem)로 불립니다. nil 이어도 됩니다.
// ctx 가 끝나면 ctx 의 오류를 돌려줍니다.
func (h *Holder[T]) WaitFirst(ctx context.Context, onWait func(attempt int, next time.Duration, problem string)) (T, error) {
	for attempt := 1; ; attempt++ {
		cur, _, err := h.Refresh(ctx)
		if err == nil {
			return cur, nil
		}

		next := h.waitFor(attempt)
		if onWait != nil {
			onWait(attempt, next, h.Problem())
		}
		if err := sleepCtx(ctx, next); err != nil {
			var zero T
			return zero, err
		}
	}
}

// Current 는 지금 쓰는 설정입니다. 아직 적용한 설정이 없으면 (제로값, false) 입니다.
func (h *Holder[T]) Current() (T, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cur, h.hasCur
}

// Problem 은 마지막 받기 · 해석 문제입니다. 정상이면 "" 입니다.
func (h *Holder[T]) Problem() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.problem
}

// Warnings 는 지금 쓰는 설정을 해석할 때 나온 경고입니다(복사본).
func (h *Holder[T]) Warnings() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]string(nil), h.warnings...)
}

// waitFor 는 attempt 번째 실패 뒤 기다릴 시간입니다.
func (h *Holder[T]) waitFor(attempt int) time.Duration {
	if i := attempt - 1; i < len(h.schedule) {
		return h.schedule[i]
	}
	return h.schedule[len(h.schedule)-1]
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
