// Package confkit 은 YAML 설정을 파일 · AWS SSM Parameter Store 에서 읽고,
// JSON Secret 을 AWS Secrets Manager 에서 읽는 패키지입니다.
//
// AWS 호출은 aws-sdk-go-v2 만 사용합니다. 기본 자격 증명 체인이 EKS Pod Identity 를 지원합니다.
//
// # 설정 규격
//
// 파일과 Parameter Store 값은 아래 규격의 YAML 입니다.
// 최상위 Param 목록에 섹션(ConfigId)마다 키 · 값(Conf)을 둡니다.
//
//	Param:
//	  - ConfigId: database
//	    Conf:
//	      Host: db.example.internal
//	      Port: 3306
//	  - ConfigId: notification
//	    Conf:
//	      Channel: alerts
//
// # 섹션 리더
//
// Reader 로 섹션의 값을 타입별로 꺼내고 검사합니다. 오류는 모아서 한 번에 돌려주고,
// 읽지 않은 섹션 · 키는 경고로 알려 줍니다.
//
//	r := confkit.NewReader(p)
//	db := r.Section("database").Required()
//	host := db.String("Host").Required()
//	port := db.Int("Port").Check(confkit.Between(1, 65535)).Default(3306)
//	if err := r.Err(); err != nil { ... }
//	warnings := r.Warnings()
//
// # 여러 설정 합치기
//
// Merge 는 여러 Param 을 섹션 단위로 합칩니다. 같은 섹션은 뒤 레이어가 통째로 이기며,
// 덮어쓴 섹션은 Override 로 돌려줍니다.
//
//	merged, overrides := confkit.Merge(base, override)
//
// # 설정 다시 받기
//
// Holder 는 원격 설정을 다시 받아 버전이 바뀌었을 때만 해석 · 적용하고,
// 받기 · 해석에 실패하면 마지막으로 적용한 설정을 유지합니다.
//
//	h := confkit.NewHolder(fetch, parse)
//	cfg, err := h.WaitFirst(ctx, onWait) // 기동 때
//	cfg, changed, err := h.Refresh(ctx)  // 주기적으로
//
// # confloader 와의 관계
//
// github.com/sizzlei/confloader 를 대체합니다. Param · Conf 타입의 이름 · 필드 · YAML 태그와
// Keyload · Conflist · InterfaceToSlice 의 동작은 같으므로 import 경로만 바꾸면 그대로 동작합니다.
// 로더는 아래처럼 바뀝니다.
//
//	confloader.FileLoader(path)                  → confkit.LoadFile(path)
//	confloader.AWSParamLoaderV2(ctx, region, k)  → confkit.LoadParam(ctx, k, confkit.WithRegion(region))
//	confloader.AWSSecretLoaderV2(ctx, region, k) → confkit.LoadSecret(ctx, k, confkit.WithRegion(region))
//
// 여러 값을 읽을 때는 NewClient 로 Client 를 한 번 만들어 재사용합니다.
// AWS 설정 로드(LoadDefaultConfig)와 서비스 클라이언트 생성이 한 번만 일어납니다.
package confkit
