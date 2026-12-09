package confkit

import (
	"bytes"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// ErrNoParam 은 YAML 에 내용은 있지만 최상위 Param 목록이 없거나 비어 있을 때의 오류입니다.
// 규격이 다른 YAML(다른 형식 · 최상위 키 오타)을 빈 설정으로 조용히 넘기지 않기 위해 둡니다.
var ErrNoParam = errors.New("YAML 에 Param 목록이 없음")

// Param 은 설정 YAML 전체입니다. 섹션 목록을 YAML 에 적힌 순서대로 담습니다.
type Param struct {
	Param []Conf `yaml:"Param"`
}

// Conf 는 섹션 하나입니다. ConfId 는 섹션 이름(YAML 키 ConfigId), Conf 는 그 섹션의 키 · 값입니다.
type Conf struct {
	ConfId string                 `yaml:"ConfigId"`
	Conf   map[string]interface{} `yaml:"Conf"`
}

// Parse 는 설정 YAML 을 Param 으로 해석합니다.
// 공백뿐인 입력은 빈 Param 을 돌려줍니다(아직 등록 전인 설정 등).
// 내용이 있는데 Param 목록이 없거나 비어 있으면 ErrNoParam 을 돌려줍니다.
func Parse(data []byte) (Param, error) {
	p, err := parse(data)
	if err != nil && !errors.Is(err, ErrNoParam) {
		return Param{}, fmt.Errorf("YAML 해석 실패: %w", err)
	}
	return p, err
}

// parse 는 Parse 의 본체입니다. 로더가 자기 문맥(경로 · 키)을 붙일 수 있도록 YAML 오류를 감싸지 않고 돌려줍니다.
func parse(data []byte) (Param, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return Param{}, nil
	}

	var p Param
	if err := yaml.Unmarshal(data, &p); err != nil {
		return Param{}, err
	}
	if len(p.Param) == 0 {
		return Param{}, ErrNoParam
	}
	return p, nil
}

// Keyload 는 섹션 id 의 키 · 값을 돌려줍니다.
//   - 같은 ConfigId 가 여러 번 있으면 마지막 섹션이 이깁니다(여러 설정을 이어 붙여 덮어쓸 때 쓰는 동작).
//   - 섹션이 없으면 nil 입니다.
//   - 복사본이 아니라 Param 이 들고 있는 map 을 그대로 돌려줍니다.
func (p Param) Keyload(id string) map[string]interface{} {
	for i := len(p.Param) - 1; i >= 0; i-- {
		if p.Param[i].ConfId == id {
			return p.Param[i].Conf
		}
	}
	return nil
}

// Conflist 는 섹션 이름을 YAML 에 적힌 순서대로 돌려줍니다. 같은 이름도 적힌 횟수만큼 나옵니다.
// 섹션이 없으면 nil 입니다.
func (p Param) Conflist() []string {
	if len(p.Param) == 0 {
		return nil
	}

	cl := make([]string, 0, len(p.Param))
	for _, v := range p.Param {
		cl = append(cl, v.ConfId)
	}
	return cl
}

// InterfaceToSlice 는 YAML 문자열 목록 값을 []string 으로 바꿉니다.
// 값이 목록이 아니거나 항목이 문자열이 아니면 panic 합니다(confloader 와 같은 동작).
//
// Deprecated: 타입이 다르면 panic 하므로 새 코드에서는 Reader 의 Section.Strings 를 씁니다. confloader 이관 호환용입니다.
func InterfaceToSlice(i interface{}) []string {
	var out []string
	for _, v := range i.([]interface{}) {
		out = append(out, v.(string))
	}
	return out
}
