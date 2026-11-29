package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/excel"
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// ImportPreview 解析上传的 Excel 文件并返回预览数据
func (s *DataTransferService) ImportPreview(ctx context.Context, c *app.RequestContext, req *data_transfer.ImportPreviewReq) (*data_transfer.ImportPreviewResp, int) {
	var resp data_transfer.ImportPreviewResp

	// 1. 加载模板
	tpl := s.templateRepo.FindByID(ctx, req.TemplateId)
	if tpl == nil {
		return nil, code.NotFound
	}

	// 2. 解析列定义
	var columns []data_transfer.ColumnDef
	columnsJSON := templateColumnsJSON(tpl.Columns)
	if err := sonic.UnmarshalString(columnsJSON, &columns); err != nil {
		return nil, code.InvalidRequest
	}

	// 3. 从 multipart form 获取文件
	fileHeader, err := c.FormFile("file")
	if err != nil {
		return nil, code.FileNotFound
	}
	// 扩展名白名单：解析器只认表格，别的类型进来只会得到一堆解析错误，
	// 而且把任意二进制丢给 excelize 去解本身就是多余的攻击面
	if !isImportExtAllowed(fileHeader.Filename) {
		return nil, code.FileInvalidType
	}
	// 大小上限：整个文件会被读进内存再交给 excelize 解，
	// 没有上限时一个几百 MB 的上传就能把进程的内存打满
	maxSize := importMaxFileSize()
	if fileHeader.Size > maxSize {
		return nil, code.FileTooLarge
	}
	file, err := fileHeader.Open()
	if err != nil {
		return nil, code.FileReadFailed
	}
	defer file.Close()

	// 读取文件内容到 buffer。用 LimitReader 再兜一次：
	// FormFile 的 Size 来自请求头，是客户端说的，不能当作事实。
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(io.LimitReader(file, maxSize+1)); err != nil {
		return nil, code.FileReadFailed
	}
	if int64(buf.Len()) > maxSize {
		return nil, code.FileTooLarge
	}

	// 4. 解析 Excel（流式，读满上限就停）
	//
	// 行数上限必须在**读取过程中**生效，不能等整表物化完再判：一个高度压缩的
	// xlsx 能解出几百万行（zip bomb 的表格形态，压缩包本身过得了大小检查），
	// 先 GetRows 再数行数的话，内存在判断之前就已经吃完了。
	// 多读一行（表头 + 上限 + 1）是为了区分"正好到上限"和"还有更多"——
	// 超限直接拒绝而不是截断，截断会让用户以为导完了，实际少了一半数据。
	allRows, err := excel.ParseExcelLimit(bytes.NewReader(buf.Bytes()), "", maxImportRows+2)
	if err != nil {
		return nil, code.FileReadFailed
	}

	if len(allRows) < 2 {
		resp.Total = 0
		resp.Rows = []*data_transfer.ImportRow{}
		return &resp, code.Success
	}
	if len(allRows)-1 > maxImportRows {
		return nil, code.FileTooLarge
	}

	// 5. 构建表头到列定义的映射
	headers := allRows[0]
	headerToCol := make(map[int]*data_transfer.ColumnDef)
	for colIdx, header := range headers {
		for i := range columns {
			if columns[i].Header == header {
				headerToCol[colIdx] = &columns[i]
				break
			}
		}
	}

	// 6. 解析数据行
	var errorCount int32
	for rowIdx, row := range allRows[1:] {
		importRow := &data_transfer.ImportRow{
			RowNumber: int32(rowIdx + 2),
			Data:      make(map[string]string),
		}

		for colIdx, cellValue := range row {
			col, ok := headerToCol[colIdx]
			if !ok {
				continue
			}
			fieldName := col.Field
			if col.ImportField != "" {
				fieldName = col.ImportField
			}
			importRow.Data[fieldName] = cellValue
		}

		// 基础校验：检查必要字段是否为空
		// 索引取指针：ColumnDef 内嵌 protoimpl.MessageState（含 sync.Mutex），按值遍历会复制锁。
		for i := range columns {
			col := &columns[i]
			fieldName := col.Field
			if col.ImportField != "" {
				fieldName = col.ImportField
			}
			if val, ok := importRow.Data[fieldName]; !ok || val == "" {
				importRow.HasError = true
				importRow.ErrorMsg = fmt.Sprintf("字段 %s (%s) 不能为空", col.Header, fieldName)
				errorCount++
				break
			}
		}

		resp.Rows = append(resp.Rows, importRow)
	}

	resp.Total = int32(len(resp.Rows))
	resp.ErrorCount = errorCount

	return &resp, code.Success
}

// 导入文件的硬上限。
const (
	// importFileWant 期望的单个导入文件上限。
	importFileWant int64 = 8 << 20 // 8MB
	// multipartSlack multipart 表单除文件本体外的 boundary / 字段头开销余量。
	multipartSlack int64 = 64 << 10
	// maxImportRows 单次导入最多的数据行数（不含表头）。
	maxImportRows = 10000
)

// importMaxFileSize 实际生效的上限：宣称的上限必须是框架真能收下的上限。
//
// Hertz 有全局 MaxRequestBodySize（APP_SERVER_MAX_REQUEST_BODY_SIZE，默认 4MiB），
// 超过它的请求在进 handler 之前就被回一个裸的 413，前端拿不到 JSON message，
// 只能显示 "Request failed with status code 413"。所以取两者较小值。
// （与官网配图上传 sitecms.siteImageMaxSize 同一套算法。）
func importMaxFileSize() int64 {
	limit := importFileWant
	if globals.Cfg != nil && globals.Cfg.Server.MaxRequestBodySize > 0 {
		if body := int64(globals.Cfg.Server.MaxRequestBodySize) - multipartSlack; body < limit {
			limit = body
		}
	}
	if limit < 0 {
		limit = 0
	}
	return limit
}

// isImportExtAllowed 只接受表格扩展名。
// 判断按扩展名而不是 Content-Type：后者由客户端随便填，没有任何证明力。
//
// 不含 .csv：解析走的是 excelize.OpenReader，它只认 xlsx（zip 容器），
// 传 CSV 进来必定报"打开 Excel 失败"。放在白名单里只会让用户以为支持、
// 传上去再收到一句看不懂的读取失败。
func isImportExtAllowed(name string) bool {
	return strings.ToLower(filepath.Ext(name)) == ".xlsx"
}
