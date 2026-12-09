package confkit

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// DefaultRegion 은 WithRegion 도 AWS 기본 설정(AWS_REGION · 프로필)도 리전을 정하지 않았을 때 쓰는 리전입니다.
var DefaultRegion = "ap-northeast-2"

// DefaultTimeout 은 AWS 호출 1건(재시도 포함)의 기본 제한 시간입니다. WithTimeout 으로 바꿉니다.
const DefaultTimeout = 30 * time.Second

// Option 은 NewClient · LoadParam · LoadSecret 의 설정입니다.
type Option func(*options)

type options struct {
	region   string
	awsCfg   *aws.Config
	loadOpts []func(*config.LoadOptions) error
	timeout  time.Duration
}

// WithRegion 은 리전을 지정합니다. AWS 기본 설정 · WithLoadOptions 의 리전보다 우선합니다.
func WithRegion(region string) Option {
	return func(o *options) { o.region = region }
}

// WithAWSConfig 는 이미 만든 aws.Config 를 그대로 씁니다. 이때 AWS 기본 설정 로드(LoadDefaultConfig)는 하지 않고
// WithLoadOptions 도 쓰지 않습니다. 리전은 WithRegion > cfg.Region > DefaultRegion 순서입니다.
func WithAWSConfig(cfg aws.Config) Option {
	return func(o *options) { o.awsCfg = &cfg }
}

// WithLoadOptions 는 AWS 기본 설정 로드(config.LoadDefaultConfig)에 옵션을 전달합니다(프로필 · 엔드포인트 등).
func WithLoadOptions(fns ...func(*config.LoadOptions) error) Option {
	return func(o *options) { o.loadOpts = append(o.loadOpts, fns...) }
}

// WithTimeout 은 AWS 호출 1건(재시도 포함)의 제한 시간을 바꿉니다. 0 이하이면 제한하지 않습니다.
// 넘긴 ctx 에 더 이른 deadline 이 있으면 그쪽이 먼저 적용됩니다.
func WithTimeout(d time.Duration) Option {
	return func(o *options) { o.timeout = d }
}

// Client 는 SSM · Secrets Manager 를 읽는 클라이언트입니다.
// AWS 설정 로드와 서비스 클라이언트 생성은 NewClient 에서 한 번만 하므로, 여러 값을 읽을 때는 재사용합니다.
// 여러 고루틴에서 함께 써도 됩니다.
type Client struct {
	ssm     *ssm.Client
	secrets *secretsmanager.Client
	region  string
	timeout time.Duration
}

// NewClient 는 Client 를 만듭니다.
func NewClient(ctx context.Context, opts ...Option) (*Client, error) {
	o := options{timeout: DefaultTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	var cfg aws.Config
	if o.awsCfg != nil {
		cfg = *o.awsCfg
		if o.region != "" {
			cfg.Region = o.region
		}
	} else {
		loadOpts := o.loadOpts
		if o.region != "" {
			// 마지막 옵션이 이기므로 WithRegion 을 뒤에 둡니다. 자격 증명 공급자도 이 리전으로 만들어집니다.
			loadOpts = append(append([]func(*config.LoadOptions) error{}, o.loadOpts...), config.WithRegion(o.region))
		}

		var err error
		cfg, err = config.LoadDefaultConfig(ctx, loadOpts...)
		if err != nil {
			return nil, fmt.Errorf("AWS 설정 로드 실패: %w", err)
		}
	}
	if cfg.Region == "" {
		cfg.Region = DefaultRegion
	}

	return &Client{
		ssm:     ssm.NewFromConfig(cfg),
		secrets: secretsmanager.NewFromConfig(cfg),
		region:  cfg.Region,
		timeout: o.timeout,
	}, nil
}

// Region 은 이 Client 가 호출하는 리전입니다.
func (c *Client) Region() string {
	return c.region
}

// Param 은 Parameter Store 값(SecureString 은 복호화)을 설정 YAML 로 읽어 Param 으로 돌려줍니다.
func (c *Client) Param(ctx context.Context, key string) (Param, error) {
	ctx, cancel := c.callContext(ctx)
	defer cancel()

	out, err := c.ssm.GetParameter(ctx, &ssm.GetParameterInput{
		Name:           aws.String(key),
		WithDecryption: aws.Bool(true),
	})
	if err != nil {
		return Param{}, fmt.Errorf("SSM 파라미터 조회 실패(key=%s): %w", key, err)
	}
	if out.Parameter == nil || out.Parameter.Value == nil {
		return Param{}, fmt.Errorf("SSM 파라미터 값 없음(key=%s)", key)
	}

	p, err := parse([]byte(*out.Parameter.Value))
	if err != nil {
		return Param{}, fmt.Errorf("SSM 파라미터 해석 실패(key=%s): %w", key, err)
	}
	return p, nil
}

// Secret 은 Secrets Manager 의 SecretString(JSON 객체)을 map 으로 돌려줍니다.
// encoding/json 으로 해석하므로 숫자는 float64 입니다. SecretBinary 로 저장된 Secret 은 오류입니다.
func (c *Client) Secret(ctx context.Context, key string) (map[string]interface{}, error) {
	ctx, cancel := c.callContext(ctx)
	defer cancel()

	out, err := c.secrets.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("Secret 조회 실패(key=%s): %w", key, err)
	}
	if out.SecretString == nil {
		return nil, fmt.Errorf("Secret 문자열 값 없음(key=%s)", key)
	}

	data := make(map[string]interface{})
	if err := json.Unmarshal([]byte(*out.SecretString), &data); err != nil {
		return nil, fmt.Errorf("Secret JSON 해석 실패(key=%s): %w", key, err)
	}
	return data, nil
}

// callContext 는 호출 1건에 제한 시간을 겁니다.
func (c *Client) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.timeout)
}

// LoadParam 은 Client 를 만들어 Parameter Store 값 하나를 읽습니다. 여러 값을 읽을 때는 NewClient 를 씁니다.
func LoadParam(ctx context.Context, key string, opts ...Option) (Param, error) {
	c, err := NewClient(ctx, opts...)
	if err != nil {
		return Param{}, err
	}
	return c.Param(ctx, key)
}

// LoadSecret 은 Client 를 만들어 Secret 하나를 읽습니다. 여러 값을 읽을 때는 NewClient 를 씁니다.
func LoadSecret(ctx context.Context, key string, opts ...Option) (map[string]interface{}, error) {
	c, err := NewClient(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return c.Secret(ctx, key)
}
