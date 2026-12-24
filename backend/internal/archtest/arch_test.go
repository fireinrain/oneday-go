// Package archtest 用静态扫描守住架构依赖规则（见 AGENTS.md 架构优化补充规则）。
//
// 规则：
//  1. platform 不得导入 modules / transport；
//  2. modules 不得导入 transport；
//  3. modules 不得导入 Echo（HTTP 适配已迁到 transport/http/handlers/<domain>）；
//  4. transport/http 不得导入具体行情源（marketdata 子包）、store 或数据库实现；
//  5. store 不得导入 modules / transport / Echo；
//  6. jobs 不得导入 transport/http；
//  7. cmd/server 只能依赖 bootstrap（不得直接依赖 modules/platform/store）；
//  8. modules 中不得声明 *store.Store 字段/参数（review/storeadapter 适配器除外）。
//
// 合理例外写在白名单里并注明原因，不得简单忽略所有违规。
package archtest

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

const internalPrefix = "github.com/fireinrain/oneday-go/backend/internal/"

const echoImport = "github.com/labstack/echo/v5"

// allowList 记录允许的例外（当前为空）。
var allowList = map[string]string{}

type goFile struct {
	rel     string // 相对 backend/ 的路径，使用 / 分隔
	pkgDir  string // 相对 backend/ 的目录
	imports []string
}

func scan(t *testing.T) []goFile {
	t.Helper()
	fset := token.NewFileSet()
	var files []goFile
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parsed, perr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if perr != nil {
			return perr
		}
		rel := filepath.ToSlash(path)
		imgs := make([]string, 0, len(parsed.Imports))
		for _, imp := range parsed.Imports {
			imgs = append(imgs, strings.Trim(imp.Path.Value, `"`))
		}
		files = append(files, goFile{
			rel:     rel,
			pkgDir:  filepath.ToSlash(filepath.Dir(path)),
			imports: imgs,
		})
		return nil
	})
	if err != nil {
		t.Fatalf("扫描源码失败: %v", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files
}

func hasImport(imports []string, prefix string) (string, bool) {
	for _, imp := range imports {
		if imp == prefix || strings.HasPrefix(imp, prefix+"/") {
			return imp, true
		}
	}
	return "", false
}

func TestArchitectureDependencies(t *testing.T) {
	// 从 backend 目录运行；go test 的工作目录是包目录（internal/archtest）。
	if err := chdirModuleRoot(); err != nil {
		t.Fatalf("切换模块根目录失败: %v", err)
	}
	files := scan(t)
	if len(files) == 0 {
		t.Fatal("未扫描到任何 Go 文件")
	}

	var violations []string
	report := func(f goFile, rule, detail string) {
		violations = append(violations, f.rel+": ["+rule+"] "+detail)
	}

	for _, f := range files {
		// 1. platform 不得依赖 modules / transport。
		if strings.HasPrefix(f.pkgDir, "internal/platform") {
			if imp, ok := hasImport(f.imports, internalPrefix+"modules"); ok {
				report(f, "platform-no-modules", "导入 "+imp)
			}
			if imp, ok := hasImport(f.imports, internalPrefix+"transport"); ok {
				report(f, "platform-no-transport", "导入 "+imp)
			}
		}

		// 2/3. modules 不得依赖 transport，也不得导入 Echo（HTTP 适配在 transport/http/handlers）。
		if strings.HasPrefix(f.pkgDir, "internal/modules") {
			if imp, ok := hasImport(f.imports, internalPrefix+"transport"); ok {
				report(f, "modules-no-transport", "导入 "+imp)
			}
			if _, ok := hasImport(f.imports, echoImport); ok {
				report(f, "modules-no-echo", "业务模块不得导入 Echo（HTTP 适配应在 transport/http/handlers）")
			}
			// 8. 不得声明 *store.Store（review/storeadapter 是允许的适配器）。
			if !strings.Contains(f.rel, "/storeadapter/") && hasRawStoreField(f.rel) {
				report(f, "modules-no-raw-store", "业务模块应定义自己的 Store 小接口，不得直接依赖 *store.Store")
			}
		}

		// 4. transport/http 不得导入具体行情源、store、数据库实现。
		if strings.HasPrefix(f.pkgDir, "internal/transport/http") {
			if imp, ok := hasImport(f.imports, internalPrefix+"platform/marketdata"); ok {
				report(f, "transport-no-provider", "导入 "+imp)
			}
			if imp, ok := hasImport(f.imports, internalPrefix+"store"); ok {
				report(f, "transport-no-store", "导入 "+imp)
			}
			if imp, ok := hasImport(f.imports, internalPrefix+"platform/database"); ok {
				report(f, "transport-no-database", "导入 "+imp)
			}
		}

		// 5. store 不得导入 modules / transport / Echo。
		if strings.HasPrefix(f.pkgDir, "internal/store") {
			if imp, ok := hasImport(f.imports, internalPrefix+"modules"); ok {
				report(f, "store-no-modules", "导入 "+imp)
			}
			if imp, ok := hasImport(f.imports, internalPrefix+"transport"); ok {
				report(f, "store-no-transport", "导入 "+imp)
			}
			if imp, ok := hasImport(f.imports, echoImport); ok {
				report(f, "store-no-echo", "导入 "+imp)
			}
		}

		// 6. jobs 不得导入 transport/http。
		if strings.HasPrefix(f.pkgDir, "internal/jobs") {
			if imp, ok := hasImport(f.imports, internalPrefix+"transport"); ok {
				report(f, "jobs-no-transport", "导入 "+imp)
			}
		}

		// 7. cmd/server 只能依赖 bootstrap。
		if strings.HasPrefix(f.pkgDir, "cmd/server") {
			for _, imp := range f.imports {
				if strings.HasPrefix(imp, internalPrefix) && !strings.HasPrefix(imp, internalPrefix+"bootstrap") {
					report(f, "cmd-only-bootstrap", "导入 "+imp)
				}
			}
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("发现 %d 处架构依赖违规:\n%s", len(violations), strings.Join(violations, "\n"))
	}
	t.Logf("已检查 %d 个 Go 文件，架构依赖规则全部通过（白名单 %d 项）", len(files), len(allowList))
}

// chdirModuleRoot 把工作目录切到 backend/（模块根）。
func chdirModuleRoot() error {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return errors.New("无法定位测试文件")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	return os.Chdir(root)
}

// hasRawStoreField 检查源码（非注释）是否仍声明 *store.Store。
func hasRawStoreField(path string) bool {
	src, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	// 去掉行注释与块注释后再匹配类型用法。
	text := string(src)
	for {
		i := strings.Index(text, "/*")
		if i < 0 {
			break
		}
		j := strings.Index(text[i+2:], "*/")
		if j < 0 {
			break
		}
		text = text[:i] + text[i+2+j+2:]
	}
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		if strings.Contains(line, "*store.Store") {
			return true
		}
	}
	return false
}
