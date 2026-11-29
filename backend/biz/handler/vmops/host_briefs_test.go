package vmops

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseHostBriefIDs(t *testing.T) {
	cases := []struct {
		in   string
		want []int64
	}{
		{"", []int64{}},
		{"1,2,3", []int64{1, 2, 3}},
		{" 7 , 8 ", []int64{7, 8}},
		{"3,3,2,3", []int64{3, 2}},
		{"0,-1,abc,5,1.5", []int64{5}},
		{",,", []int64{}},
	}
	for _, tc := range cases {
		if got := parseHostBriefIDs(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q → %v，want %v", tc.in, got, tc.want)
		}
	}

	parts := make([]string, 0, 300)
	for i := 1; i <= 300; i++ {
		parts = append(parts, strconv.Itoa(i))
	}
	if got := parseHostBriefIDs(strings.Join(parts, ",")); len(got) != hostBriefMaxIDs {
		t.Errorf("超过上限应截到 %d 个，got %d", hostBriefMaxIDs, len(got))
	}
}
