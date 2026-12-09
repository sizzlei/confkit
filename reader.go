package confkit

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
)

// Reader 는 Param 에서 섹션 · 값을 꺼내면서 오류와 경고를 모읍니다.
//
//   - 오류는 첫 건에서 멈추지 않고 전부 모아 Err 로 한 번에 돌려줍니다.
//     설정을 고쳐 다시 돌릴 때마다 다음 누락이 하나씩 드러나는 일을 막습니다.
//   - 읽은 섹션 · 키를 기록해 두었다가, 읽지 않은 섹션 · 키를 Warnings 로 알려 줍니다.
//     오타로 키가 무시되어 기본값으로 조용히 도는 일을 막습니다.
//   - 오류 · 경고 문구에는 문자열 값을 넣지 않습니다(비밀값일 수 있음). 숫자 · 기간 범위 오류만 실제 값을 보여 줍니다.
//
// 한 번 읽고 끝내는 용도이며 여러 고루틴에서 함께 쓰면 안 됩니다.
type Reader struct {
	p      Param
	errs   []error
	warns  []string
	known  map[string]bool     // 아는 최상위 섹션 이름(읽으려 한 이름 · 별칭 · KnownSections)
	byName map[string]*Section // 읽은 최상위 섹션(찾은 이름 기준)
}

// NewReader 는 p 를 읽는 Reader 를 만듭니다.
func NewReader(p Param) *Reader {
	return &Reader{
		p:      p,
		known:  make(map[string]bool),
		byName: make(map[string]*Section),
	}
}

// Section 은 최상위 섹션을 돌려줍니다. aliases 는 같은 섹션의 다른 이름이며 앞 이름부터 찾습니다.
// 섹션이 없어도 nil 이 아닌 빈 Section 을 돌려주므로 그대로 값을 꺼내면 됩니다(값은 모두 "없음").
// 같은 이름이 여러 번 있으면 마지막 섹션을 읽습니다(Keyload 와 같음).
func (r *Reader) Section(name string, aliases ...string) *Section {
	names := append([]string{name}, aliases...)
	for _, n := range names {
		r.known[n] = true
	}

	found, conf, ok := name, map[string]interface{}(nil), false
	for _, n := range names {
		if c, exists := r.lookup(n); exists {
			found, conf, ok = n, c, true
			break
		}
	}
	if s, dup := r.byName[found]; dup {
		return s
	}

	s := newSection(r, nil, found, found, conf, ok)
	r.byName[found] = s
	return s
}

// KnownSections 는 이 Reader 가 읽지 않지만 알고 있는 섹션입니다(다른 곳에서 읽는 섹션 등).
// 모르는 섹션 경고에서 빠지며, 키 검사도 하지 않습니다.
func (r *Reader) KnownSections(names ...string) {
	for _, n := range names {
		r.known[n] = true
	}
}

// Errorf 는 여러 값을 함께 봐야 하는 검사(둘 다 있거나 둘 다 비어야 함 등)의 오류를 남깁니다.
func (r *Reader) Errorf(format string, args ...interface{}) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

// Warnf 는 기동을 막지는 않지만 알려야 할 내용을 남깁니다. Warnings 의 끝에 붙습니다.
func (r *Reader) Warnf(format string, args ...interface{}) {
	r.warns = append(r.warns, fmt.Sprintf(format, args...))
}

// Err 는 모은 오류를 errors.Join 으로 합쳐 돌려줍니다. 없으면 nil 입니다.
func (r *Reader) Err() error {
	return errors.Join(r.errs...)
}

// Warnings 는 읽지 않은 섹션 · 키와 Warnf 로 남긴 경고를 돌려줍니다.
// 섹션은 YAML 순서, 같은 섹션 안의 키는 이름순이며 중첩 섹션은 부모 바로 뒤에 둡니다.
// 같은 섹션이 여러 번 있으면 실제로 읽는 마지막 섹션만 봅니다.
func (r *Reader) Warnings() []string {
	var out []string
	seen := make(map[string]bool, len(r.p.Param))
	for _, c := range r.p.Param {
		if seen[c.ConfId] {
			continue
		}
		seen[c.ConfId] = true

		if !r.known[c.ConfId] {
			out = append(out, fmt.Sprintf("모르는 섹션 %s — 읽지 않습니다(섹션 이름 대소문자를 확인하세요)", c.ConfId))
			continue
		}
		if s := r.byName[c.ConfId]; s != nil {
			out = append(out, s.unknownKeys()...)
		}
	}
	return append(out, r.warns...)
}

// lookup 은 섹션 name 을 찾습니다. 같은 이름이 여러 번이면 마지막 것입니다.
func (r *Reader) lookup(name string) (map[string]interface{}, bool) {
	for i := len(r.p.Param) - 1; i >= 0; i-- {
		if r.p.Param[i].ConfId == name {
			return r.p.Param[i].Conf, true
		}
	}
	return nil, false
}

// record 는 경로 하나의 오류를 남깁니다. 목록 항목 오류(itemError)는 경로에 [i] 를 붙입니다.
func (r *Reader) record(path string, err error) {
	if ie, ok := err.(*itemError); ok {
		path = path + "[" + strconv.Itoa(ie.index) + "]"
		err = ie.err
	}
	r.errs = append(r.errs, &fieldError{path: path, msg: err.Error()})
}

// fieldError 는 "경로: 사유" 형식의 오류입니다.
type fieldError struct {
	path string
	msg  string
}

func (e *fieldError) Error() string {
	return e.path + ": " + e.msg
}

// itemError 는 목록의 index 번째 항목 오류입니다. Reader 가 경로에 [index] 를 붙입니다.
type itemError struct {
	index int
	err   error
}

func (e *itemError) Error() string {
	return "[" + strconv.Itoa(e.index) + "]: " + e.err.Error()
}

func (e *itemError) Unwrap() error {
	return e.err
}

// Section 은 섹션 하나(최상위 섹션 · 중첩 map · map 목록의 항목)입니다.
// 값은 String · Int 같은 접근자로 꺼내며, 꺼낸 키는 읽은 키로 기록됩니다.
type Section struct {
	r        *Reader
	parent   *Section
	path     string // 오류 · 경고에 쓰는 경로(예: "Server", "Server.Limits", "Server.Routes[0]")
	name     string // 찾은 이름(없으면 요청한 첫 이름)
	conf     map[string]interface{}
	exists   bool
	broken   bool // 값은 있지만 map 이 아니어서 이미 오류를 남김
	required bool

	read     map[string]bool     // 읽었거나 Known 으로 표시한 키
	retired  map[string]string   // 더 이상 쓰지 않는 키 → 안내 문구
	children map[string]*Section // 경로 → 중첩 섹션(같은 경로를 다시 읽으면 재사용)
	order    []*Section          // 중첩 섹션을 만든 순서(경고 순서)
}

func newSection(r *Reader, parent *Section, path, name string, conf map[string]interface{}, exists bool) *Section {
	return &Section{
		r:        r,
		parent:   parent,
		path:     path,
		name:     name,
		conf:     conf,
		exists:   exists,
		read:     make(map[string]bool),
		retired:  make(map[string]string),
		children: make(map[string]*Section),
	}
}

// Required 는 이 섹션이 반드시 있어야 한다고 표시합니다. 없으면 "필수 섹션이 없습니다" 오류를 한 번 남기고,
// 이 섹션(과 그 아래)의 키 필수 오류는 생략합니다(같은 원인으로 오류가 쏟아지지 않도록).
func (s *Section) Required() *Section {
	if s.required {
		return s
	}
	s.required = true
	if !s.exists && !s.broken && !s.parentAbsent() {
		s.r.record(s.path, errors.New("필수 섹션이 없습니다"))
	}
	return s
}

// Exists 는 섹션이 있는지입니다. 이름만 있고 키가 없는 섹션도 있는 것으로 봅니다.
func (s *Section) Exists() bool {
	return s.exists
}

// Name 은 찾은 섹션 · 키 이름입니다. 별칭으로 찾았으면 별칭, 없으면 요청한 첫 이름입니다.
func (s *Section) Name() string {
	return s.name
}

// Path 는 오류 · 경고에 쓰는 경로입니다.
func (s *Section) Path() string {
	return s.path
}

// Keys 는 섹션에 있는 키를 이름순으로 돌려줍니다(키를 미리 알 수 없는 map 용). 읽은 키로 기록하지 않습니다.
func (s *Section) Keys() []string {
	keys := make([]string, 0, len(s.conf))
	for k := range s.conf {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Has 는 key(없으면 aliases)가 null 이 아닌 값으로 적혀 있는지입니다. 빈 문자열 · 빈 목록도 적힌 것으로 봅니다.
// 접근자는 빈 값을 키가 없는 것과 똑같이 "없음"으로 보므로, 둘을 구분해야 할 때 씁니다
// (적었으면 비울 수 없고 빼면 기본값인 값, 빈 목록이 "끔"이라는 뜻인 값 등).
// 요청한 이름을 모두 읽은 키로 기록하므로, 값을 비워 둔(null) 키도 모르는 키로 경고하지 않습니다.
func (s *Section) Has(key string, aliases ...string) bool {
	_, _, _, ok := s.lookup(key, aliases)
	return ok
}

// Known 은 읽지 않았지만 아는 키로 표시합니다(조건에 따라 읽는 키 등). 모르는 키 경고에서 빠집니다.
func (s *Section) Known(keys ...string) {
	for _, k := range keys {
		s.read[k] = true
	}
}

// Retired 는 더 이상 쓰지 않는 키와 그 이유입니다. 설정에 남아 있으면 "<경로>.<키> 는 <why> — 지워 주세요" 경고를 냅니다.
func (s *Section) Retired(key, why string) {
	s.retired[key] = why
}

// Failf 는 이 섹션 key 의 오류를 남깁니다(값 여러 개를 함께 봐야 하는 검사 등). key 가 비면 섹션 경로에 남깁니다.
func (s *Section) Failf(key, format string, args ...interface{}) {
	path := s.path
	if key != "" {
		path += "." + key
	}
	s.r.record(path, fmt.Errorf(format, args...))
}

// Sub 는 값이 map 인 키를 중첩 섹션으로 돌려줍니다. 없어도 nil 이 아닌 빈 Section 입니다.
// 따옴표 없는 숫자 키가 있으면 오류입니다(YAML 이 숫자로 읽어 앞자리 0 이 사라질 수 있음).
func (s *Section) Sub(key string, aliases ...string) *Section {
	path, name, raw, ok := s.lookup(key, aliases)
	if c, dup := s.children[path]; dup {
		return c
	}

	c := newSection(s.r, s, path, name, nil, false)
	s.addChild(c)
	if !ok {
		return c
	}
	m, err := toMap(raw)
	if err != nil {
		s.r.record(path, err)
		c.broken = true
		return c
	}
	c.conf, c.exists = m, true
	return c
}

// MapList 는 값이 map 목록인 키를 항목별 Section 으로 돌려줍니다(경로 "<키>[i]").
// 항목마다 읽은 키를 기록하므로 항목 안의 모르는 키도 경고합니다. 빈 목록은 "없음"입니다.
func (s *Section) MapList(key string, aliases ...string) Value[[]*Section] {
	path, _, raw, ok := s.lookup(key, aliases)
	v := Value[[]*Section]{sec: s, path: path}
	if !ok {
		return v
	}

	list, isList := raw.([]interface{})
	if !isList {
		s.r.record(path, fmt.Errorf("목록이어야 합니다(실제: %T)", raw))
		v.failed = true
		return v
	}
	if len(list) == 0 {
		return v
	}

	out := make([]*Section, 0, len(list))
	for i, item := range list {
		itemPath := path + "[" + strconv.Itoa(i) + "]"
		if c, dup := s.children[itemPath]; dup {
			out = append(out, c)
			continue
		}
		m, err := toMap(item)
		if err != nil {
			s.r.record(itemPath, err)
			v.failed = true
			return v
		}
		c := newSection(s.r, s, itemPath, itemPath, m, true)
		s.addChild(c)
		out = append(out, c)
	}
	v.val, v.present = out, true
	return v
}

// lookup 은 key(없으면 aliases 순서)를 찾고, 요청한 이름을 모두 읽은 키로 기록합니다.
// 값이 nil(YAML 에서 값을 비운 키)이면 없는 것으로 봅니다.
func (s *Section) lookup(key string, aliases []string) (path, name string, raw interface{}, ok bool) {
	s.read[key] = true
	for _, a := range aliases {
		s.read[a] = true
	}

	if v, exists := s.conf[key]; exists && v != nil {
		return s.path + "." + key, key, v, true
	}
	for _, a := range aliases {
		if v, exists := s.conf[a]; exists && v != nil {
			return s.path + "." + a, a, v, true
		}
	}
	return s.path + "." + key, key, nil, false
}

func (s *Section) addChild(c *Section) {
	s.children[c.path] = c
	s.order = append(s.order, c)
}

// parentAbsent 는 위쪽 섹션 중 필수인데 없는 것이 있는지입니다. 있으면 그 오류 하나로 충분합니다.
func (s *Section) parentAbsent() bool {
	for p := s.parent; p != nil; p = p.parent {
		if p.required && !p.exists {
			return true
		}
	}
	return false
}

// absentRequired 는 이 섹션이나 위쪽 섹션이 필수인데 없어서 오류를 이미 남겼는지입니다.
func (s *Section) absentRequired() bool {
	for c := s; c != nil; c = c.parent {
		if (c.required && !c.exists) || c.broken {
			return true
		}
	}
	return false
}

// unknownKeys 는 읽지 않은 키 경고를 돌려줍니다(이름순, 중첩 섹션은 뒤에 만든 순서대로).
func (s *Section) unknownKeys() []string {
	var keys []string
	for k := range s.conf {
		if !s.read[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if why, ok := s.retired[k]; ok {
			out = append(out, fmt.Sprintf("%s.%s 는 %s — 지워 주세요", s.path, k, why))
			continue
		}
		out = append(out, fmt.Sprintf("%s 에 모르는 키 %s — 읽지 않습니다(오타인지 확인하세요)", s.path, k))
	}
	for _, c := range s.order {
		out = append(out, c.unknownKeys()...)
	}
	return out
}

// toMap 은 YAML 중첩 map 을 키가 문자열인 map 으로 맞춥니다.
// yaml 은 키가 모두 문자열이면 map[string]interface{}, 아니면 map[interface{}]interface{} 로 읽습니다.
func toMap(v interface{}) (map[string]interface{}, error) {
	switch m := v.(type) {
	case map[string]interface{}:
		return m, nil
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(m))
		for k, val := range m {
			ks, ok := k.(string)
			if !ok {
				shown := fmt.Sprint(k)
				if f, isFloat := k.(float64); isFloat {
					shown = strconv.FormatFloat(f, 'f', -1, 64) // 1.2e+10 대신 읽힌 그대로(앞자리 0 이 사라진 것이 보이게)
				}
				return nil, fmt.Errorf(`키 %s 는 따옴표로 감싼 문자열이어야 합니다 — 숫자로 읽혀 앞자리 0 이 사라질 수 있습니다(예: "0123")`, shown)
			}
			out[ks] = val
		}
		return out, nil
	}
	return nil, fmt.Errorf("map 이어야 합니다(실제: %T)", v)
}
