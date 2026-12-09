package confkit

import (
	"fmt"
	"os"
)

// LoadFile 은 설정 YAML 파일을 읽어 Param 으로 돌려줍니다.
// 파일을 읽지 못하면 오류입니다(confloader.FileLoader 는 읽기 오류를 버리고 빈 설정을 돌려줬습니다).
func LoadFile(path string) (Param, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Param{}, fmt.Errorf("설정 파일 읽기 실패(path=%s): %w", path, err)
	}

	p, err := parse(data)
	if err != nil {
		return Param{}, fmt.Errorf("설정 파일 해석 실패(path=%s): %w", path, err)
	}
	return p, nil
}
