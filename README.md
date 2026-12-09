# confkit

YAML 설정을 파일 · AWS SSM Parameter Store 에서 읽고, JSON Secret 을 AWS Secrets Manager 에서 읽는 Go 패키지입니다.

- AWS 호출은 [aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2) 만 사용합니다. 기본 자격 증명 체인이 EKS Pod Identity 를 지원합니다.
- [confloader](https://github.com/sizzlei/confloader) 를 대체합니다. 타입 · 헬퍼 동작이 같아서 import 경로와 로더 호출만 바꾸면 됩니다.

## 설치

```sh
go get github.com/sizzlei/confkit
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

- 접근자(`String` · `ID` · `Int` · `Bool` · `Duration` · `Clock` · `Strings`) → `Check(...)` → `Required()` · `Default(v)` · `Get()` 순서로 씁니다.
- 오류는 첫 건에서 멈추지 않고 모두 모읍니다. 문구는 `경로: 사유` 이며 문자열 값은 넣지 않습니다.
- 읽은 키를 기록해 두었다가 읽지 않은 섹션 · 키를 `Warnings` 로 알려 줍니다. 키 목록 표를 따로 관리하지 않아도 됩니다.
  - 조건에 따라 읽는 키는 `Known(keys...)`, 다른 곳에서 읽는 섹션은 `KnownSections(names...)` 로 표시합니다.
- 중첩 map 은 `Sub(key)`, map 목록은 `MapList(key)` 로 읽으며 항목 안의 모르는 키도 경고합니다.
- 여러 값을 함께 봐야 하는 검사는 `Section.Failf` · `Reader.Errorf` 로 같은 오류 목록에 남깁니다.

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
| `Sub` · `MapList` | 키가 문자열인 map / map 목록 | 따옴표 없는 숫자 키(앞자리 0 이 사라질 수 있음) |

### 검사 함수

| 함수 | 대상 |
|---|---|
| `Min(lo)` · `Max(hi)` · `Between(lo, hi)` | 숫자 · `time.Duration` |
| `OneOf(vals...)` | 같은 타입 값 중 하나 |
| `Match(re, want)` | 정규식(`want` 는 오류에 보여 줄 형식 설명) |
| `Each(fn)` · `Unique` | 문자열 목록의 항목마다 · 중복 금지(오류 경로에 `[i]`) |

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

## confloader 에서 옮기기

| confloader | confkit |
|---|---|
| `FileLoader(path)` | `LoadFile(path)` — 파일을 읽지 못하면 오류(confloader 는 빈 설정) |
| `AWSParamLoader(region, key)` · `AWSParamLoaderV2(ctx, region, key)` | `LoadParam(ctx, key, WithRegion(region))` |
| `AWSSecretLoader(region, key)` · `AWSSecretLoaderV2(ctx, region, key)` | `LoadSecret(ctx, key, WithRegion(region))` |
| `Param` · `Conf` · `Keyload` · `Conflist` · `InterfaceToSlice` | 같음(새 코드는 섹션 리더 사용) |

달라진 동작은 두 가지입니다.

- 파일이 없거나 읽지 못하면 오류입니다.
- 내용이 있는데 `Param` 목록이 없는 YAML 은 `ErrNoParam` 입니다(confloader 는 빈 설정).

## 라이선스

MIT
