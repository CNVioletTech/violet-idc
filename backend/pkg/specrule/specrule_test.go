package specrule

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/bytedance/sonic"
)

type vectorFile struct {
	Cases []struct {
		Name  string    `json:"name"`
		Specs []Spec    `json:"specs"`
		Rules []Rule    `json:"rules"`
		Sel   Selection `json:"sel"`
		Want  struct {
			Visible    map[string]bool `json:"visible"`
			Violations *[]struct {
				Rule  int    `json:"rule"`
				Code  string `json:"code"`
				Value string `json:"value"`
			} `json:"violations"`
			Allowed  map[string][]string `json:"allowed"`
			Texts    []string            `json:"texts"`
			DeadEnds *[]string           `json:"dead_ends"`
			Values   *[]struct {
				Code   string `json:"code"`
				Reason string `json:"reason"`
			} `json:"values"`
		} `json:"expect"`
	} `json:"cases"`
}

// TestVectors 与控制台 spec-rules.ts 共用的用例。
func TestVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vf vectorFile
	if err := sonic.Unmarshal(raw, &vf); err != nil {
		t.Fatal(err)
	}
	for _, c := range vf.Cases {
		t.Run(c.Name, func(t *testing.T) {
			vis := Visible(c.Specs, c.Sel)
			for code, want := range c.Want.Visible {
				if vis[code] != want {
					t.Errorf("visible[%s] = %v, want %v", code, vis[code], want)
				}
			}
			vs := Check(c.Specs, c.Rules, c.Sel)
			if c.Want.Violations != nil {
				var got []string
				for _, v := range vs {
					got = append(got, v.Code+"="+v.Value+"#"+strconv.Itoa(v.Rule))
				}
				var want []string
				for _, v := range *c.Want.Violations {
					want = append(want, v.Code+"="+v.Value+"#"+strconv.Itoa(v.Rule))
				}
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Errorf("violations = %v, want %v", got, want)
				}
			}
			for code, want := range c.Want.Allowed {
				got := AllowedValues(c.Specs, c.Rules, c.Sel, code)
				if len(got) == 0 && len(want) == 0 {
					continue
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("allowed[%s] = %v, want %v", code, got, want)
				}
			}
			if len(c.Want.Texts) > 0 {
				var got []string
				for _, v := range vs {
					got = append(got, ViolationText(c.Specs, c.Rules, v))
				}
				if !reflect.DeepEqual(got, c.Want.Texts) {
					t.Errorf("texts = %q, want %q", got, c.Want.Texts)
				}
			}
			if c.Want.DeadEnds != nil {
				des, _ := DeadEnds(c.Specs, c.Rules, 10)
				got := []string{}
				for _, d := range des {
					got = append(got, d.Text(c.Specs))
				}
				if !reflect.DeepEqual(got, append([]string{}, *c.Want.DeadEnds...)) {
					t.Errorf("dead ends = %q, want %q", got, *c.Want.DeadEnds)
				}
			}
			if c.Want.Values != nil {
				var got, want []string
				for _, is := range CheckValues(c.Specs, c.Sel, nil) {
					got = append(got, is.Code+":"+is.Reason)
				}
				for _, is := range *c.Want.Values {
					want = append(want, is.Code+":"+is.Reason)
				}
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Errorf("value issues = %v, want %v", got, want)
				}
			}
		})
	}
}

// TestVectorsInSyncWithConsole 两个仓库并排检出时，前端那份用例必须与这里逐字一致。
func TestVectorsInSyncWithConsole(t *testing.T) {
	other := filepath.Join("..", "..", "..", "code_eleadmim", "scripts", "spec-rules-vectors.json")
	b, err := os.ReadFile(other)
	if err != nil {
		t.Skip("控制台仓库不在旁边，跳过：", err)
	}
	a, _ := os.ReadFile("testdata/vectors.json")
	if string(a) != string(b) {
		t.Fatalf("%s 与 testdata/vectors.json 不一致，改用例要两边同步", other)
	}
}

func TestValidate(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	bad := []Rule{
		{When: []Clause{{Code: "cpu", Op: OpIn, Values: []string{"4"}}}},
		{Then: []Clause{{Code: "", Op: OpIn, Values: []string{"4"}}}},
		{Then: []Clause{{Code: "mem", Op: "eq", Values: []string{"4"}}}},
		{Then: []Clause{{Code: "mem", Op: OpIn}}},
		{Then: []Clause{{Code: "mem", Op: OpIn, Min: f(8), Max: f(4)}}},
	}
	for i, r := range bad {
		if Validate(r) == nil {
			t.Errorf("rule %d 应当不合法", i)
		}
	}
	if err := Validate(Rule{Then: []Clause{{Code: "mem", Op: OpNotIn, Min: f(4)}}}); err != nil {
		t.Errorf("合法规则报错: %v", err)
	}
}

func TestLintDefaultsAndDangling(t *testing.T) {
	specs := []Spec{
		{Code: "cpu", Name: "CPU", Unit: "核", Options: []Option{{"2核", "2"}, {"4核", "4"}}, Default: "4"},
		{Code: "mem", Name: "内存", Unit: "GB", Options: []Option{{"2GB", "2"}, {"8GB", "8"}}, Default: "2"},
	}
	rules := []Rule{
		{When: []Clause{{Code: "cpu", Op: OpIn, Values: []string{"4"}}}, Then: []Clause{{Code: "mem", Op: OpIn, Values: []string{"8", "16"}}}},
		{When: []Clause{{Code: "gone", Op: OpIn, Values: []string{"1"}}}, Then: []Clause{{Code: "mem", Op: OpIn, Values: []string{"8"}}}},
	}
	var msgs []string
	for _, is := range Lint(specs, rules) {
		msgs = append(msgs, is.Message)
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{"已没有 16 这些档位", "条件里的规格「gone」已不存在", "默认配置不满足这条规则：CPU 为 4核 时，内存 只能选 8GB、16GB（当前选的是 2GB）"} {
		if !strings.Contains(all, want) {
			t.Errorf("lint 缺少 %q，实际：\n%s", want, all)
		}
	}
}

func TestCandidatesLargeRangeUsesKeyPoints(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	sp := Spec{Code: "bw", Min: f(1), Max: f(100000), Step: f(1)}
	rules := []Rule{{Then: []Clause{{Code: "bw", Op: OpIn, Min: f(200), Max: f(500)}}}}
	got := Candidates(sp, rules)
	want := []string{"1", "199", "200", "500", "501", "100000"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	if a := AllowedValues([]Spec{sp}, rules, Selection{}, "bw"); !reflect.DeepEqual(a, []string{"200", "500"}) {
		t.Fatalf("allowed = %v", a)
	}
}
