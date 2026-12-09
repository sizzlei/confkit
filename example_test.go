package confkit_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sizzlei/confkit"
)

func ExampleParse() {
	p, err := confkit.Parse([]byte(`Param:
  - ConfigId: database
    Conf:
      Host: db.example.internal
      Port: 3306
  - ConfigId: notification
    Conf:
      Channel: alerts
`))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(p.Conflist(), p.Keyload("database")["Port"])

	// Param 목록이 없는 YAML 은 ErrNoParam 입니다.
	_, err = confkit.Parse([]byte("Host: db.example.internal\n"))
	fmt.Println(errors.Is(err, confkit.ErrNoParam))
	// Output:
	// [database notification] 3306
	// true
}

func ExampleNewReader() {
	p, _ := confkit.Parse([]byte(`Param:
  - ConfigId: database
    Conf:
      Host: db.example.internal
      Port: 3306
      Schemas: [orders, billing]
      Timeout: 5s
      Hots: typo
  - ConfigId: notification
    Conf:
      Channel: alerts
`))

	r := confkit.NewReader(p)
	db := r.Section("database").Required()
	host := db.String("Host").Required()
	port := db.Int("Port").Check(confkit.Between(1, 65535)).Default(3306)
	schemas := db.Strings("Schemas").Required()
	timeout := db.Duration("Timeout").Check(confkit.Min(time.Second)).Default(10 * time.Second)
	dryRun := db.Bool("Dry_Run").Default(true)
	channel := r.Section("notification").String("Channel").Default("")

	if err := r.Err(); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(host, port, schemas, timeout, dryRun, channel)
	for _, w := range r.Warnings() {
		fmt.Println(w)
	}
	// Output:
	// db.example.internal 3306 [orders billing] 5s true alerts
	// database 에 모르는 키 Hots — 읽지 않습니다(오타인지 확인하세요)
}

func ExampleReader_Err() {
	p, _ := confkit.Parse([]byte(`Param:
  - ConfigId: server
    Conf:
      Port: abc
      Workers: 0
`))

	r := confkit.NewReader(p)
	s := r.Section("server")
	s.String("Listen").Required()
	s.Int("Port").Default(8080)
	s.Int("Workers").Check(confkit.Min(1)).Default(4)

	// 첫 오류에서 멈추지 않고 전부 모아 돌려줍니다.
	fmt.Println(r.Err())
	// Output:
	// server.Listen: 필수 값이 비어 있습니다
	// server.Port: 정수여야 합니다(숫자가 아닌 문자열)
	// server.Workers: 1 이상이어야 합니다(실제: 0)
}

// 접근자는 빈 목록을 키가 없는 것과 똑같이 봅니다. 둘을 구분해야 하면 Has 로 먼저 확인합니다.
func ExampleSection_Has() {
	p, _ := confkit.Parse([]byte(`Param:
  - ConfigId: job
    Conf:
      Run_Times: []
      Remind_Days: []
      Retry_Days: [30, 7, "1"]
`))

	r := confkit.NewReader(p)
	job := r.Section("job")

	// 빼면 기본값, 적었으면 비울 수 없음
	runTimes := []string{"10:00", "16:00"}
	if job.Has("Run_Times") {
		runTimes = job.Strings("Run_Times").Required()
	}
	// 빼면 기본값, 빈 목록은 "끔"
	remind := []int{7, 3, 1}
	if job.Has("Remind_Days") {
		remind, _ = job.Ints("Remind_Days").Get()
	}
	retry := job.Ints("Retry_Days").Check(confkit.Each(confkit.Between(1, 60)), confkit.Unique).Default([]int{1})

	fmt.Println(runTimes == nil, remind == nil, retry)
	fmt.Println(r.Err())
	// Output:
	// true true [30 7 1]
	// job.Run_Times: 필수 값이 비어 있습니다
}

func ExampleMerge() {
	base, _ := confkit.Parse([]byte(`Param:
  - ConfigId: database
    Conf:
      Host: base.example.internal
      Port: 3306
  - ConfigId: notification
    Conf:
      Channel: alerts
`))
	override, _ := confkit.Parse([]byte(`Param:
  - ConfigId: database
    Conf:
      Host: override.example.internal
`))

	merged, overrides := confkit.Merge(base, override)
	fmt.Println(merged.Conflist())
	fmt.Println(merged.Keyload("database")) // 섹션을 통째로 바꾸므로 Port 는 남지 않습니다.
	for _, o := range overrides {
		fmt.Printf("%s: 레이어 %d → %d\n", o.Section, o.Prev, o.Layer)
	}
	// Output:
	// [database notification]
	// map[Host:override.example.internal]
	// database: 레이어 0 → 1
}

func ExampleNewHolder() {
	type appConfig struct{ Workers int }

	// 원격 설정을 흉내 냅니다: 첫 설정 → 같은 버전 → 잘못된 새 버전 → 정상 새 버전
	responses := []confkit.Snapshot{
		{Version: "1", Data: []byte("Param:\n  - ConfigId: app\n    Conf:\n      Workers: 4\n")},
		{Version: "1", Data: []byte("Param:\n  - ConfigId: app\n    Conf:\n      Workers: 4\n")},
		{Version: "2", Data: []byte("Param:\n  - ConfigId: app\n    Conf:\n      Workers: 0\n")},
		{Version: "3", Data: []byte("Param:\n  - ConfigId: app\n    Conf:\n      Workers: 8\n")},
	}
	next := 0
	fetch := func(context.Context) (confkit.Snapshot, error) {
		s := responses[next]
		next++
		return s, nil
	}
	parse := func(s confkit.Snapshot) (appConfig, []string, error) {
		p, err := confkit.Parse(s.Data)
		if err != nil {
			return appConfig{}, nil, err
		}
		r := confkit.NewReader(p)
		c := appConfig{Workers: r.Section("app").Required().Int("Workers").Check(confkit.Min(1)).Required()}
		return c, r.Warnings(), r.Err()
	}

	h := confkit.NewHolder(fetch, parse)
	ctx := context.Background()

	cfg, _ := h.WaitFirst(ctx, nil)
	fmt.Println("시작:", cfg.Workers)
	for i := 0; i < 3; i++ {
		cfg, changed, err := h.Refresh(ctx)
		fmt.Println(cfg.Workers, changed, err)
	}
	// Output:
	// 시작: 4
	// 4 false <nil>
	// 4 false app.Workers: 1 이상이어야 합니다(실제: 0)
	// 8 true <nil>
}
