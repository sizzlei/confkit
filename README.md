# confkit

YAML 설정을 읽고, 검사하고, 합치고, 다시 받아 쓰는 Go 패키지입니다.

- **로더**: 파일 · AWS SSM Parameter Store(YAML), AWS Secrets Manager(JSON) 를 읽습니다. AWS 호출은 [aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2) 만 쓰며, 기본 자격 증명 체인이 EKS Pod Identity 를 지원합니다.
- **섹션 리더**: 값을 타입별로 꺼내고 검사합니다. 오류는 모아서 한 번에 돌려주고, 읽지 않은 섹션 · 키(오타)는 경고로 알려 줍니다.
- **Merge**: 여러 설정을 섹션 단위로 합치고, 덮어쓴 섹션을 알려 줍니다.
- **Holder**: 원격 설정을 다시 받아 바뀌었을 때만 적용하고, 실패하면 마지막 정상 설정을 유지합니다.

[confloader](https://github.com/sizzlei/confloader) 를 대체합니다. 타입 · 헬퍼 동작이 같아서 import 경로와 로더 호출만 바꾸면 됩니다([옮기기](#confloader-에서-옮기기)).

목차: [설치](#설치) · [설정 규격](#설정-규격) · [사용법](#사용법) · [옵션](#옵션) · [오류](#오류) · [섹션 리더](#섹션-리더--값-꺼내기--검사--모르는-키-경고) · [Merge](#여러-설정-합치기--merge) · [Holder](#설정-다시-받기--holder) · [confloader 에서 옮기기](#confloader-에서-옮기기)

실행되는 예제는 [example_test.go](example_test.go) 에 있습니다(`go test` 가 출력까지 확인).

## 설치

```sh
go get github.com/sizzlei/confkit@latest
```

Go 1.22 이상이 필요합니다.

## 설정 규격

파일과 Parameter Store 값은 아래 규격의 YAML 입니다. 최상위 `Param` 목록에 섹션(`ConfigId`)마다 키 · 값(`Conf`)을 둡니다.

```yaml
Param:
  - ConfigId: database
    Conf:
      Host: db.example.internal
      Port: 3306
      Schemas:
        - orders
        - billing

  - ConfigId: notification
    Conf:
      Channel: alerts
```

`Param` 목록이 없는 YAML 은 `ErrNoParam` 오류입니다. 공백뿐인 입력은 빈 설정입니다.

## 사용법

### 파일

```go
p, err := confkit.LoadFile("config.yml")
if err != nil {
	return err
}
db := p.Keyload("database")
host, _ := db["Host"].(string)
```

### Parameter Store

```go
ctx := context.Background()

p, err := confkit.LoadParam(ctx, "/app/prod/config", confkit.WithRegion("ap-northeast-2"))
if err != nil {
	return err
}
fmt.Println(p.Conflist()) // [database notification]
```

SecureString 은 복호화해서 읽습니다.

### Secrets Manager

```go
secret, err := confkit.LoadSecret(ctx, "app/prod/db")
if err != nil {
	return err
}
username, _ := secret["username"].(string)
```

SecretString 은 JSON 객체여야 하며, 숫자는 `float64` 로 읽힙니다. SecretBinary 로 저장된 Secret 은 오류입니다.

### 여러 값을 읽을 때 — Client 재사용

`LoadParam` · `LoadSecret` 은 호출마다 AWS 설정을 새로 읽습니다. 여러 값을 읽을 때는 `Client` 를 한 번 만들어 재사용합니다.

```go
c, err := confkit.NewClient(ctx, confkit.WithRegion("ap-northeast-2"))
if err != nil {
	return err
}
appCfg, err := c.Param(ctx, "/app/prod/config")
// ...
dbSecret, err := c.Secret(ctx, "app/prod/db")
```

`Client` 는 여러 고루틴에서 함께 써도 됩니다.

## 옵션

| 옵션 | 설명 |
|---|---|
| `WithRegion(region)` | 리전 지정. 아래 우선순위에서 가장 앞 |
| `WithAWSConfig(cfg)` | 이미 만든 `aws.Config` 를 그대로 사용(AWS 기본 설정 로드를 건너뜀) |
| `WithLoadOptions(fns...)` | `config.LoadDefaultConfig` 에 옵션 전달(프로필 · 엔드포인트 등) |
| `WithTimeout(d)` | 호출 1건(재시도 포함) 제한 시간. 기본 `DefaultTimeout`(30초), 0 이하이면 제한 없음 |

리전 우선순위는 `WithRegion` → AWS 기본 설정(`WithLoadOptions` · `AWS_REGION` · 프로필, `WithAWSConfig` 면 그 `cfg.Region`) → `DefaultRegion`(`ap-northeast-2`) 입니다.

```go
import awsconfig "github.com/aws/aws-sdk-go-v2/config"

p, err := confkit.LoadParam(ctx, key,
	confkit.WithLoadOptions(awsconfig.WithSharedConfigProfile("dev")))
```

## 오류

- 오류 문구에는 키 · 경로를 넣고 값은 넣지 않습니다.
- SDK 오류를 감싸서 돌려주므로 `errors.As` 로 꺼낼 수 있습니다.

```go
var nf *types.ParameterNotFound // github.com/aws/aws-sdk-go-v2/service/ssm/types
if errors.As(err, &nf) {
	// 파라미터 없음
}
```

## 섹션 리더 — 값 꺼내기 · 검사 · 모르는 키 경고

`Keyload` 결과 map 에서 타입 단언으로 값을 꺼내는 대신 `Reader` 를 씁니다.

```go
r := confkit.NewReader(p)
db := r.Section("database").Required()
noti := r.Section("notification")

cfg := Config{
	Host:     db.String("Host").Required(),
	Port:     db.Int("Port").Check(confkit.Between(1, 65535)).Default(3306),
	Schemas:  db.Strings("Schemas").Required(),
	Timeout:  db.Duration("Timeout").Check(confkit.Min(time.Second)).Default(10 * time.Second),
	DryRun:   db.Bool("Dry_Run").Default(true),
	RunAt:    db.Clock("Run_At").Default(confkit.Clock{Hour: 3}),
	Channel:  noti.String("Channel", "Channel_Name").Default(""), // 뒤 이름은 별칭
}
db.Retired("Old_Key", "더 이상 쓰지 않습니다")

if err := r.Err(); err != nil {
	return err // 오류를 전부 모아 한 번에(errors.Join)
}
for _, w := range r.Warnings() {
	log.Println(w) // 모르는 섹션 · 키, 폐기 키
}
```

- 접근자(`String` · `ID` · `Int` · `Bool` · `Duration` · `Clock` · `Strings` · `Ints`) → `Check(...)` → `Required()` · `Default(v)` · `Get()` 순서로 씁니다.
- 오류는 첫 건에서 멈추지 않고 모두 모읍니다. 문구는 `경로: 사유` 이며 문자열 값은 넣지 않습니다.
- 읽은 키를 기록해 두었다가 읽지 않은 섹션 · 키를 `Warnings` 로 알려 줍니다. 키 목록 표를 따로 관리하지 않아도 됩니다.
  - 조건에 따라 읽는 키는 `Known(keys...)`, 다른 곳에서 읽는 섹션은 `KnownSections(names...)` 로 표시합니다.
- 중첩 map 은 `Sub(key)`, map 목록은 `MapList(key)` 로 읽으며 항목 안의 모르는 키도 경고합니다.
- 여러 값을 함께 봐야 하는 검사는 `Section.Failf` · `Reader.Errorf` 로 같은 오류 목록에 남깁니다.
- 접근자는 빈 문자열 · 빈 목록을 키가 없는 것과 똑같이 "없음"으로 봅니다. 둘을 구분해야 하면 `Has(key)` 로 먼저 확인합니다.
  - `Has` 는 null 이 아닌 값으로 적혀 있으면 true(빈 값도 true)이고, 물어본 키를 읽은 키로 기록합니다.

```go
// 적으면 비울 수 없고, 빼면 기본값
times := defaultTimes
if sec.Has("Run_Times") {
	times = sec.Strings("Run_Times").Required() // [] 면 "필수 값이 비어 있습니다"
}

// 빈 목록이 "끔" 이라는 뜻인 값
days := defaultDays
if sec.Has("Remind_Days") {
	days, _ = sec.Ints("Remind_Days").Check(confkit.Each(confkit.Between(0, 60))).Get() // [] → nil(끔)
}
```

### 타입 규칙

| 접근자 | 받는 값 | 오류 |
|---|---|---|
| `String` | 문자열(앞뒤 공백 정리, 빈 문자열은 없음) | 숫자 · bool 등 |
| `ID` | 문자열 또는 정수 → 문자열 | 소수 · 그 밖 |
| `Int` | 정수, 소수부 없는 실수, 숫자 문자열 | 소수부가 있는 값(잘라서 받지 않음) |
| `Bool` | `true` · `false`, 문자열 `"true"` · `"false"`(대소문자 무시) | 그 밖(조용히 false 로 넘기지 않음) |
| `Duration` | `"30s"` · `"5m"` · `"1h30m"` | 단위 없는 숫자 |
| `Clock` | `"HH:MM"`(24시간제) | 그 밖 |
| `Strings` | 문자열 목록(항목 공백 정리, 빈 목록은 없음) | 목록 아님 · 문자열 아닌 항목 · 빈 항목 |
| `Ints` | 정수 목록(항목은 `Int` 와 같은 규칙 · 숫자 문자열 허용, 빈 목록은 없음) | 목록 아님 · 정수 아닌 항목 · 빈 항목 |
| `Sub` · `MapList` | 키가 문자열인 map / map 목록 | 따옴표 없는 숫자 키(앞자리 0 이 사라질 수 있음) |

### 검사 함수

| 함수 | 대상 |
|---|---|
| `Min(lo)` · `Max(hi)` · `Between(lo, hi)` | 숫자 · `time.Duration` |
| `OneOf(vals...)` | 같은 타입 값 중 하나 |
| `Match(re, want)` | 정규식(`want` 는 오류에 보여 줄 형식 설명) |
| `Each(fn)` · `Unique` | 목록(`Strings` · `Ints`)의 항목마다 · 중복 금지(오류 경로에 `[i]`) |

직접 만든 `func(T) error` 도 `Check` 에 넘길 수 있습니다.

## 여러 설정 합치기 — Merge

설정을 여러 곳(기본값 파일 · 원격 설정 · Parameter Store 등)에서 읽어 합칠 때 씁니다.

```go
base, err := confkit.LoadFile("defaults.yml")
// ...
override, err := c.Param(ctx, "/app/prod/config")
// ...
merged, overrides := confkit.Merge(base, override)
for _, o := range overrides {
	log.Printf("레이어 %d 의 %s 섹션이 레이어 %d 를 덮어씀", o.Layer, o.Section, o.Prev)
}
r := confkit.NewReader(merged)
```

- 같은 섹션은 뒤 레이어가 **통째로** 이깁니다. 키 단위로 섞지 않으므로, 뒤 섹션에 없는 키가 앞 섹션에서 남지 않습니다.
- 결과는 섹션 이름당 하나이며, 섹션이 처음 나온 순서입니다.
- 레이어 사이에서 덮어쓴 섹션을 `Override{Section, Layer, Prev}` 로 돌려줍니다(레이어 번호는 인자 순서, 0부터). 경고로 알릴지, 어떤 섹션을 예외로 둘지는 호출하는 쪽이 정합니다.
- 한 레이어 안에 같은 섹션이 여러 번이면 마지막 것을 씁니다(`Keyload` 와 같음).
- 섹션의 `Conf` map 은 복사하지 않습니다.

## 설정 다시 받기 — Holder

설정을 원격에서 주기적으로 다시 받아 쓰는 서비스용입니다. 받는 방법과 해석 방법을 함수로 넘깁니다.

```go
fetch := func(ctx context.Context) (confkit.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	text, updatedAt, err := client.FetchConfig(ctx) // 서비스의 원격 설정 API
	if err != nil {
		return confkit.Snapshot{}, fmt.Errorf("설정 서버에서 받지 못함: %w", err)
	}
	return confkit.Snapshot{Data: []byte(text), Version: updatedAt.UTC().Format(time.RFC3339Nano)}, nil
}
parse := func(s confkit.Snapshot) (*Config, []string, error) {
	remote, err := confkit.Parse(s.Data)
	if err != nil {
		return nil, nil, err
	}
	merged, _ := confkit.Merge(remote, local) // local: 기동 때 읽어 둔 설정
	return fromParam(merged)                  // Reader 로 값 · 경고 · 오류
}

h := confkit.NewHolder(fetch, parse)

// 기동: 맞는 설정을 받을 때까지 5s · 10s · 20s · 40s · 1m 간격으로 다시 받음
cfg, err := h.WaitFirst(ctx, func(attempt int, next time.Duration, problem string) {
	log.Printf("설정 대기 %d회차(%s 후 다시): %s", attempt, next, problem)
})

// 돌고 있을 때: 주기적으로
cfg, changed, err := h.Refresh(ctx)
if err != nil {
	log.Printf("마지막 설정으로 계속: %s", h.Problem())
} else if changed {
	apply(cfg)
	for _, w := range h.Warnings() {
		log.Println(w)
	}
}
```

- `Refresh` 는 버전(`Snapshot.Version`)이 바뀌었을 때만 해석합니다. 버전이 비어 있으면 원문의 sha256 으로 비교합니다.
- 받기 · 해석에 실패하면 마지막으로 적용한 설정을 그대로 두고 오류를 돌려줍니다. 지난번에 실패한 버전이 다시 오면 다시 해석하지 않고 같은 오류를 돌려줍니다.
- `Problem()` 은 마지막 문제(정상이면 `""`)로 상태 화면 등에 씁니다. 오류 문자열을 그대로 쓰므로 앞에 붙일 설명은 받기 · 해석 함수의 오류에 넣습니다.
- 재시도 간격은 `WithWaitSchedule(steps...)` 로 바꿉니다(마지막 간격 반복).
- 여러 고루틴에서 함께 써도 됩니다.

## confloader 에서 옮기기

1~4 만 하면 기존 코드가 그대로 동작합니다. 5 는 원할 때 레포별로 천천히 해도 됩니다.

### 1. 의존성 바꾸기

```sh
go get github.com/sizzlei/confkit@latest
# import 를 바꾼 뒤(2)
go mod tidy
```

`go mod tidy` 뒤 go.mod 에서 `github.com/sizzlei/confloader` 가 빠집니다. 다른 곳에서 쓰지 않으면 `github.com/aws/aws-sdk-go`(v1) · `github.com/jmespath/go-jmespath` 도 함께 빠집니다.

태그를 올린 직후에는 Go 모듈 프록시가 새 버전을 아직 모를 수 있습니다. 그럴 때는 `GOPROXY=direct go get github.com/sizzlei/confkit@<버전>` 으로 받습니다.

### 2. import · 이름 바꾸기

```go
import "github.com/sizzlei/confkit" // 이전: "github.com/sizzlei/confloader"
```

코드의 `confloader.` 를 `confkit.` 로 바꿉니다. 별칭으로 import 한 곳(`conf "github.com/sizzlei/confloader"` 등)도 있으니, 로더 호출은 패키지 이름 대신 함수 이름(`AWSParamLoader` · `AWSSecretLoader` · `FileLoader`)으로 찾습니다.

### 3. 로더 호출 바꾸기

| confloader | confkit |
|---|---|
| `FileLoader(path)` | `LoadFile(path)` |
| `AWSParamLoader(region, key)` · `AWSParamLoaderV2(ctx, region, key)` | `LoadParam(ctx, key, WithRegion(region))` |
| `AWSSecretLoader(region, key)` · `AWSSecretLoaderV2(ctx, region, key)` | `LoadSecret(ctx, key, WithRegion(region))` |
| `Param` · `Conf` · `Keyload` · `Conflist` · `InterfaceToSlice` | 그대로 |

여러 값을 읽는다면 `NewClient` 로 한 번 만들어 재사용합니다.

### 4. 달라진 동작 확인

- 파일이 없거나 읽지 못하면 오류입니다(confloader 는 빈 설정).
- 내용이 있는데 `Param` 목록이 없는 YAML 은 `ErrNoParam` 입니다(confloader 는 빈 설정).
- AWS 호출 1건에 기본 30초 제한이 걸립니다(`WithTimeout` 으로 변경).

### 5. (선택) 직접 만든 보조 코드를 confkit 로 바꾸기

`Keyload` 결과 map 을 다루려고 각자 만들어 둔 코드는 아래처럼 바꿀 수 있습니다.

| 지금 코드 | confkit |
|---|---|
| `getString` · `firstNonEmpty(a, b)` | `String(key, alias)` |
| `toInt` · `requiredInt` · 범위 검사 | `Int(key).Check(Min(…) · Between(…))` · `Required()` |
| `toBool` · 키가 없으면 true 인 값 | `Bool(key).Default(true)` |
| `parseClock` · `time.ParseDuration` | `Clock(key)` · `Duration(key)` |
| 문자열 목록 · 형식 · 중복 검사 | `Strings(key).Check(Each(Match(re, "설명")), Unique)` |
| 정수 목록 · 범위 · 중복 검사 | `Ints(key).Check(Each(Between(…)), Unique)` |
| 키가 있는지(빈 값과 키 없음 구분) | `Has(key)` |
| 필수 누락을 모아 알리는 `validate` | `Required()` + `Reader.Err()` |
| `knownKeys` · `checkKeys` · `unknownKeys` · `retiredKeys` | `Reader.Warnings()` + `Known` · `KnownSections` · `Retired` |
| 원격 YAML 파싱 + 이어 붙이기 + 덮어쓰기 경고 | `Parse` + `Merge` + `[]Override` |
| 재조회 Holder · 재시도 간격 · 대기 함수 | `NewHolder` · `WaitFirst` · `Refresh` |

바꿀 때 규칙이 더 엄격해지는 곳이 있습니다. 설정 값을 먼저 확인하세요.

- 문자열 자리에 숫자가 오면 오류입니다(이전에는 흔히 빈 값으로 넘어감). 따옴표로 감싸면 됩니다.
- 정수에 소수부가 있으면 오류입니다(잘라서 받지 않음).
- Bool 은 `true` · `false` 만 받습니다(`yes` · `1` 은 오류).
- 문자열 목록에 빈 항목이 있으면 오류입니다.
- 오류 문구가 `경로: 사유` 형식으로 바뀌고, 오류를 한 번에 모아 돌려줍니다. 오류 문구를 비교하는 테스트는 고쳐야 합니다.

### 6. 확인

```sh
go list -m all | grep aws-sdk-go   # v1 을 직접 쓰지 않으면 aws-sdk-go-v2 만 나옴
go vet ./... && go test ./...
```

기존 설정 예시 파일을 읽는 테스트가 있다면 값 · 경고가 바뀌지 않았는지 함께 확인합니다.

## 라이선스

MIT
