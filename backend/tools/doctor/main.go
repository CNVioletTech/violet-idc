package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"Printf/backend_template/internal/config"
)

type check struct {
	name     string
	required bool
	ok       bool
	detail   string
}

func main() {
	checks := []check{
		commandCheck("go", true),
		commandCheck("protoc", true),
		commandCheck("hz", true),
		commandCheck("docker", false),
		fileCheck(".env.example", true),
		fileCheck(".env.compose.example", true),
		fileCheck("storage/scripts/generate.sh", true),
		fileCheck("docker-compose.yml", true),
	}

	if _, err := os.Stat(".env"); err == nil {
		if _, err := config.Load(); err != nil {
			checks = append(checks, check{
				name:     ".env",
				required: true,
				ok:       false,
				detail:   fmt.Sprintf("配置无法解析: %v", err),
			})
		} else {
			checks = append(checks, check{
				name:     ".env",
				required: true,
				ok:       true,
				detail:   "配置解析通过",
			})
		}
	} else {
		checks = append(checks, check{
			name:     ".env",
			required: false,
			ok:       false,
			detail:   "未找到，可从 .env.compose.example 复制",
		})
	}

	hasFailure := false
	fmt.Println("backend-template doctor")
	fmt.Println("=======================")
	for _, item := range checks {
		status := "OK"
		if !item.ok {
			if item.required {
				status = "FAIL"
				hasFailure = true
			} else {
				status = "WARN"
			}
		}
		fmt.Printf("[%s] %-22s %s\n", status, item.name, item.detail)
	}

	if hasFailure {
		os.Exit(1)
	}
}

func commandCheck(name string, required bool) check {
	path, err := exec.LookPath(name)
	if err != nil {
		return check{
			name:     name,
			required: required,
			ok:       false,
			detail:   "未安装或未加入 PATH",
		}
	}
	return check{
		name:     name,
		required: required,
		ok:       true,
		detail:   path,
	}
}

func fileCheck(path string, required bool) check {
	abs, err := filepath.Abs(path)
	if err != nil {
		return check{
			name:     path,
			required: required,
			ok:       false,
			detail:   err.Error(),
		}
	}
	if _, err := os.Stat(path); err != nil {
		return check{
			name:     path,
			required: required,
			ok:       false,
			detail:   "缺失",
		}
	}
	return check{
		name:     path,
		required: required,
		ok:       true,
		detail:   abs,
	}
}
