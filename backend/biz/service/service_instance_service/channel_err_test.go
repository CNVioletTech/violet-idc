package service_instance_service

import (
	"context"
	"strings"
	"testing"
)

// 给客户看的渠道原话：不带渠道名、接口路径、地址、域名和 IP，原因留着。
func TestScrubChannelText(t *testing.T) {
	for in, want := range map[string]string{
		"实例当前状态不能操作":                          "实例当前状态不能操作",
		"mofang provision: 规格缺 cpu/memory_gb": "规格缺 cpu/memory_gb",
		"zjmf: 上游主机已被锁定":                      "上游主机已被锁定",
		`upstream POST /instances/88/power: Post "https://up.example.com/api": dial tcp 10.0.0.8:443: refused`: "dial tcp [内网地址]: refused",
		"upstream POST /instances/88/power: dial tcp: lookup cloud.example.com: no such host":                  "dial tcp: lookup [渠道地址]: no such host",
		"x509: certificate is valid for a.example.com, not b.example.org":                                      "x509: certificate is valid for [渠道地址], not [渠道地址]",
		`zjmf: 没有地址: {"url":"https:\/\/panel.example.com\/vnc?password=Secret12"}`:                             `没有地址: {"url":"[渠道地址]"}`,
		`proxmox clone: Get "https://10.0.0.1:8006/api2/json": context deadline exceeded`:                      "context deadline exceeded",
		"系统 ubuntu-22.04-x64 和 Windows-2022.qcow2 不在列表里":                                                       "系统 ubuntu-22.04-x64 和 Windows-2022.qcow2 不在列表里",
	} {
		if got := scrubChannelText(in); got != want {
			t.Errorf("%s\n  想要 %s\n  得到 %s", in, want, got)
		}
	}
	// 管理员看全文
	ctx, slot := WithChannelErr(context.Background())
	NoteChannelErrForTest(ctx, "zjmf: https://panel.example.com 拒绝")
	if got := slot.TextFor(ctx); strings.Contains(got, "example.com") || strings.Contains(got, "zjmf") {
		t.Errorf("客户看到了渠道：%s", got)
	}
	if got := slot.Text(); !strings.Contains(got, "panel.example.com") {
		t.Errorf("原文应保留：%s", got)
	}
}
