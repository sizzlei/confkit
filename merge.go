package confkit

// Override 는 뒤 레이어의 섹션이 앞 레이어의 같은 섹션을 덮어쓴 기록입니다.
// 레이어 번호는 Merge 에 넘긴 순서(0부터)입니다.
type Override struct {
	Section string
	Layer   int // 이긴 레이어
	Prev    int // 덮인 레이어
}

// Merge 는 layers 를 섹션 단위로 합칩니다.
//
//   - 같은 섹션은 뒤 레이어가 통째로 이깁니다(키 단위로 섞지 않음). 이긴 섹션이 이름만 있고 키가 없어도 그대로 이깁니다.
//   - 결과는 섹션 이름당 하나이며, 섹션이 처음 나온 순서입니다(앞 레이어의 섹션 → 뒤 레이어에만 있는 섹션).
//   - 레이어 사이에서 덮어쓴 섹션을 Override 로 돌려줍니다(결과 섹션 순서 → 레이어 순서).
//     세 레이어 이상이면 덮어쓸 때마다 하나씩 남깁니다. 한 레이어 안에 같은 섹션이 여러 번이면 마지막 것을 쓰고 보고하지 않습니다(Keyload 와 같음).
//   - 섹션의 Conf map 은 복사하지 않습니다. 결과를 고치면 원래 레이어의 map 도 바뀝니다.
//
// 결과를 Keyload · Reader 로 읽으면 layers 를 순서대로 이어 붙인 Param 을 읽은 것과 같습니다.
func Merge(layers ...Param) (Param, []Override) {
	type entry struct {
		conf  Conf
		layer int
	}

	var order []string
	latest := make(map[string]*entry)
	overrides := make(map[string][]Override)

	for li, layer := range layers {
		for _, c := range layer.Param {
			e, seen := latest[c.ConfId]
			if !seen {
				order = append(order, c.ConfId)
				latest[c.ConfId] = &entry{conf: c, layer: li}
				continue
			}
			if e.layer != li {
				overrides[c.ConfId] = append(overrides[c.ConfId], Override{Section: c.ConfId, Layer: li, Prev: e.layer})
			}
			e.conf, e.layer = c, li
		}
	}

	if len(order) == 0 {
		return Param{}, nil
	}

	out := Param{Param: make([]Conf, 0, len(order))}
	var report []Override
	for _, id := range order {
		out.Param = append(out.Param, latest[id].conf)
		report = append(report, overrides[id]...)
	}
	return out, report
}
