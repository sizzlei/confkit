package confkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sizzlei/confkit"
)

// testRegion 은 DefaultRegion 과 일부러 다르게 둬서 어느 리전이 쓰였는지 구분합니다.
const testRegion = "us-west-2"

// captured 는 가짜 서버가 받은 마지막 요청입니다. 서버 고루틴이 쓰므로 잠금으로 읽습니다.
type captured struct {
	mu            sync.Mutex
	target        string
	authorization string
	body          map[string]interface{}
}

func (c *captured) get() (target, authorization string, body map[string]interface{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.target, c.authorization, c.body
}

// signedRegion 은 SigV4 서명 범위(…/<region>/<service>/aws4_request)에서 리전을 꺼냅니다.
func (c *captured) signedRegion(t *testing.T) string {
	t.Helper()
	_, auth, _ := c.get()
	i := strings.Index(auth, "Credential=")
	if i < 0 {
		t.Fatalf("Authorization 에 Credential 이 없습니다: %q", auth)
	}
	parts := strings.Split(strings.SplitN(auth[i:], ",", 2)[0], "/")
	if len(parts) < 5 {
		t.Fatalf("서명 범위를 읽지 못했습니다: %q", auth)
	}
	return parts[2]
}

// fakeAWS 는 SSM · Secrets Manager 가 쓰는 JSON 1.1 프로토콜을 흉내 내는 테스트 서버입니다.
// 요청을 기록하고 status · resp 로 응답합니다.
func fakeAWS(t *testing.T, status int, resp string) (*httptest.Server, *captured) {
	t.Helper()

	got := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("요청 본문 해석 실패: %v", err)
		}
		got.mu.Lock()
		got.target = r.Header.Get("X-Amz-Target")
		got.authorization = r.Header.Get("Authorization")
		got.body = body
		got.mu.Unlock()

		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)

	return srv, got
}

// paramResp 는 GetParameter 응답 본문입니다.
func paramResp(t *testing.T, value string) string {
	t.Helper()
	b, err := json.Marshal(map[string]interface{}{
		"Parameter": map[string]interface{}{"Name": "/test/app", "Type": "SecureString", "Value": value},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// cleanEnv 는 로컬 ~/.aws 설정 · AWS_* 환경 변수가 결과에 끼어들지 않도록 비웁니다.
func cleanEnv(t *testing.T) {
	t.Helper()
	none := filepath.Join(t.TempDir(), "none")
	t.Setenv("AWS_CONFIG_FILE", none)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", none)
	for _, k := range []string{
		"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_REGION", "AWS_DEFAULT_REGION",
		"AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_SSM", "AWS_ENDPOINT_URL_SECRETS_MANAGER",
	} {
		t.Setenv(k, "")
	}
}

var testCreds = credentials.NewStaticCredentialsProvider("AKIDTEST", "SECRETTEST", "")

// testOpts 는 실제 AWS 대신 가짜 서버로 요청하도록 하는 옵션입니다.
func testOpts(t *testing.T, endpoint string, extra ...confkit.Option) []confkit.Option {
	t.Helper()
	cleanEnv(t)
	opts := []confkit.Option{confkit.WithLoadOptions(
		config.WithBaseEndpoint(endpoint),
		config.WithCredentialsProvider(testCreds),
		config.WithRetryMaxAttempts(1),
	)}
	return append(opts, extra...)
}

func TestLoadParam(t *testing.T) {
	srv, got := fakeAWS(t, http.StatusOK, paramResp(t, testParamYAML))

	p, err := confkit.LoadParam(context.Background(), "/test/app", testOpts(t, srv.URL, confkit.WithRegion(testRegion))...)
	if err != nil {
		t.Fatalf("LoadParam 오류: %v", err)
	}

	// 요청: GetParameter 를 복호화 옵션으로, 지정한 리전 서명으로 호출해야 합니다.
	target, _, body := got.get()
	if target != "AmazonSSM.GetParameter" {
		t.Errorf("X-Amz-Target = %q", target)
	}
	if body["Name"] != "/test/app" || body["WithDecryption"] != true {
		t.Errorf("요청 본문 = %v", body)
	}
	if r := got.signedRegion(t); r != testRegion {
		t.Errorf("서명 리전 = %q, %q 이어야 합니다", r, testRegion)
	}

	// 응답: 같은 YAML 을 파일로 읽은 결과와 같아야 합니다.
	fromFile, err := confkit.LoadFile(writeFile(t, testParamYAML))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, fromFile) {
		t.Errorf("LoadFile 결과와 다릅니다\nSSM : %#v\nFile: %#v", p, fromFile)
	}
}

func TestRegionPriority(t *testing.T) {
	cases := []struct {
		name    string
		env     string // AWS_REGION
		loadOpt string // WithLoadOptions(config.WithRegion(...))
		region  string // WithRegion
		want    string
	}{
		{name: "WithRegion 이 가장 우선", env: "eu-west-1", loadOpt: "eu-central-1", region: testRegion, want: testRegion},
		{name: "WithLoadOptions 리전", env: "eu-west-1", loadOpt: "eu-central-1", want: "eu-central-1"},
		{name: "AWS_REGION", env: "eu-west-1", want: "eu-west-1"},
		{name: "아무것도 없으면 DefaultRegion", want: confkit.DefaultRegion},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := fakeAWS(t, http.StatusOK, paramResp(t, testParamYAML))
			opts := testOpts(t, srv.URL)
			t.Setenv("AWS_REGION", tc.env)
			if tc.loadOpt != "" {
				opts = append(opts, confkit.WithLoadOptions(config.WithRegion(tc.loadOpt)))
			}
			if tc.region != "" {
				opts = append(opts, confkit.WithRegion(tc.region))
			}

			c, err := confkit.NewClient(context.Background(), opts...)
			if err != nil {
				t.Fatalf("NewClient 오류: %v", err)
			}
			if c.Region() != tc.want {
				t.Errorf("Region() = %q, %q 이어야 합니다", c.Region(), tc.want)
			}
			if _, err := c.Param(context.Background(), "/test/app"); err != nil {
				t.Fatalf("Param 오류: %v", err)
			}
			if r := got.signedRegion(t); r != tc.want {
				t.Errorf("서명 리전 = %q, %q 이어야 합니다", r, tc.want)
			}
		})
	}
}

func TestWithAWSConfig(t *testing.T) {
	srv, got := fakeAWS(t, http.StatusOK, paramResp(t, testParamYAML))
	cleanEnv(t)

	// 없는 프로필을 지정하면 AWS 기본 설정 로드가 실패합니다.
	// WithAWSConfig 가 이 로드를 건너뛰는지 확인하려고 일부러 깨 둡니다.
	t.Setenv("AWS_PROFILE", "confkit-test-no-such-profile")
	if _, err := confkit.NewClient(context.Background()); err == nil {
		t.Fatal("전제 확인: 없는 프로필이면 기본 설정 로드가 실패해야 합니다")
	}

	base := aws.Config{
		Credentials:      testCreds,
		BaseEndpoint:     aws.String(srv.URL),
		RetryMaxAttempts: 1,
	}

	cases := []struct {
		name      string
		cfgRegion string
		region    string
		want      string
	}{
		{name: "리전 없는 cfg 는 DefaultRegion", want: confkit.DefaultRegion},
		{name: "cfg 의 리전", cfgRegion: "eu-west-1", want: "eu-west-1"},
		{name: "WithRegion 이 cfg 보다 우선", cfgRegion: "eu-west-1", region: testRegion, want: testRegion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			cfg.Region = tc.cfgRegion
			opts := []confkit.Option{confkit.WithAWSConfig(cfg)}
			if tc.region != "" {
				opts = append(opts, confkit.WithRegion(tc.region))
			}

			c, err := confkit.NewClient(context.Background(), opts...)
			if err != nil {
				t.Fatalf("NewClient 오류: %v", err)
			}
			if _, err := c.Param(context.Background(), "/test/app"); err != nil {
				t.Fatalf("Param 오류: %v", err)
			}
			if r := got.signedRegion(t); r != tc.want || c.Region() != tc.want {
				t.Errorf("서명 리전 = %q · Region() = %q, %q 이어야 합니다", r, c.Region(), tc.want)
			}
		})
	}
}

func TestParamTimeout(t *testing.T) {
	// 응답하지 않는 서버입니다. 정리는 나중에 등록한 것부터 돌므로 release 를 먼저 닫아 srv.Close 가 기다리지 않게 합니다.
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	start := time.Now()
	_, err := confkit.LoadParam(context.Background(), "/test/app",
		testOpts(t, srv.URL, confkit.WithTimeout(100*time.Millisecond))...)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, context.DeadlineExceeded 여야 합니다", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("제한 시간이 적용되지 않았습니다: %v", elapsed)
	}
}

func TestParamNotFound(t *testing.T) {
	srv, _ := fakeAWS(t, http.StatusBadRequest, `{"__type":"ParameterNotFound","message":"not found"}`)

	_, err := confkit.LoadParam(context.Background(), "/test/missing", testOpts(t, srv.URL)...)
	var nf *types.ParameterNotFound
	if !errors.As(err, &nf) {
		t.Fatalf("SDK 오류(ParameterNotFound)를 꺼낼 수 있어야 합니다: %v", err)
	}
	if !strings.Contains(err.Error(), "/test/missing") {
		t.Errorf("오류에 키가 없습니다: %v", err)
	}
}

func TestParamNoParam(t *testing.T) {
	srv, _ := fakeAWS(t, http.StatusOK, paramResp(t, "Host: db.example.internal\n"))

	_, err := confkit.LoadParam(context.Background(), "/test/app", testOpts(t, srv.URL)...)
	if !errors.Is(err, confkit.ErrNoParam) {
		t.Fatalf("err = %v, ErrNoParam 이어야 합니다", err)
	}
	if !strings.Contains(err.Error(), "/test/app") {
		t.Errorf("오류에 키가 없습니다: %v", err)
	}
}

func TestLoadSecret(t *testing.T) {
	resp, _ := json.Marshal(map[string]interface{}{
		"Name":         "test/secret",
		"SecretString": `{"username":"admin","password":"p@ss","port":3306}`,
	})
	srv, got := fakeAWS(t, http.StatusOK, string(resp))

	data, err := confkit.LoadSecret(context.Background(), "test/secret", testOpts(t, srv.URL, confkit.WithRegion(testRegion))...)
	if err != nil {
		t.Fatalf("LoadSecret 오류: %v", err)
	}

	target, _, body := got.get()
	if target != "secretsmanager.GetSecretValue" {
		t.Errorf("X-Amz-Target = %q", target)
	}
	if body["SecretId"] != "test/secret" {
		t.Errorf("요청 본문 = %v", body)
	}
	if r := got.signedRegion(t); r != testRegion {
		t.Errorf("서명 리전 = %q, %q 이어야 합니다", r, testRegion)
	}

	// encoding/json 으로 해석하므로 숫자는 float64 입니다(confloader 와 같음).
	want := map[string]interface{}{"username": "admin", "password": "p@ss", "port": float64(3306)}
	if !reflect.DeepEqual(data, want) {
		t.Errorf("data = %v", data)
	}
}

func TestSecretBinary(t *testing.T) {
	srv, _ := fakeAWS(t, http.StatusOK, `{"Name":"test/binary","SecretBinary":"YmluYXJ5"}`)

	_, err := confkit.LoadSecret(context.Background(), "test/binary", testOpts(t, srv.URL)...)
	if err == nil || !strings.Contains(err.Error(), "test/binary") {
		t.Fatalf("SecretBinary 는 키를 담은 오류여야 합니다: %v", err)
	}
}

func TestSecretNotJSONObject(t *testing.T) {
	srv, _ := fakeAWS(t, http.StatusOK, `{"Name":"test/plain","SecretString":"plain-text"}`)

	_, err := confkit.LoadSecret(context.Background(), "test/plain", testOpts(t, srv.URL)...)
	if err == nil || !strings.Contains(err.Error(), "test/plain") {
		t.Fatalf("JSON 객체가 아닌 Secret 은 키를 담은 오류여야 합니다: %v", err)
	}
	if strings.Contains(err.Error(), "plain-text") {
		t.Errorf("오류에 Secret 값이 들어가면 안 됩니다: %v", err)
	}
}
