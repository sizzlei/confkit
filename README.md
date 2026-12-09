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

## confloader 에서 옮기기

| confloader | confkit |
|---|---|
| `FileLoader(path)` | `LoadFile(path)` — 파일을 읽지 못하면 오류(confloader 는 빈 설정) |
| `AWSParamLoader(region, key)` · `AWSParamLoaderV2(ctx, region, key)` | `LoadParam(ctx, key, WithRegion(region))` |
| `AWSSecretLoader(region, key)` · `AWSSecretLoaderV2(ctx, region, key)` | `LoadSecret(ctx, key, WithRegion(region))` |
| `Param` · `Conf` · `Keyload` · `Conflist` · `InterfaceToSlice` | 같음 |

달라진 동작은 두 가지입니다.

- 파일이 없거나 읽지 못하면 오류입니다.
- 내용이 있는데 `Param` 목록이 없는 YAML 은 `ErrNoParam` 입니다(confloader 는 빈 설정).

## 라이선스

MIT
