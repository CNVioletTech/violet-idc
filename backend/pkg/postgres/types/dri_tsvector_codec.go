package types

import (
	"bytes"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgtype"
	"sort"
	"strings"
)

type LexemePos struct {
	Position uint16
	Weight   uint8
}

type Lexeme struct {
	Text string
	Pos  []LexemePos
}

type TSVector struct {
	Lexemes []Lexeme
}

type tsVectorTextEncodePlan struct{}

func (tsVectorTextEncodePlan) Encode(value any, buf []byte) (newBuf []byte, err error) {
	if str, ok := value.(string); ok {
		return append(buf, []byte(str)...), nil
	}

	if tsv, ok := value.(TSVector); ok {
		return append(buf, []byte(tsv.toText())...), nil
	}

	return nil, errors.ErrUnsupported
}

type tsVectorTextScanPlan struct{}

func (tsVectorTextScanPlan) Scan(src []byte, target any) error {
	str, ok := target.(*string)
	if !ok {
		return errors.ErrUnsupported
	}

	*str = string(src)
	return nil
}

type tsVectorBinaryScanPlan struct{}

func (tsVectorBinaryScanPlan) Scan(src []byte, target any) error {
	var newTsv TSVector
	err := newTsv.fromBinary(src)
	if err != nil {
		return err
	}

	if str, ok := target.(*string); ok {
		*str = newTsv.toText()
		return nil
	}

	if tsv, ok := target.(*TSVector); ok {
		*tsv = newTsv
		return nil
	}

	return errors.ErrUnsupported
}

type TsVectorCodec struct{}

func (t TsVectorCodec) FormatSupported(fmt int16) bool {
	switch fmt {
	case pgtype.TextFormatCode:
		return true
	case pgtype.BinaryFormatCode:
		return true
	default:
		return false
	}
}

func (TsVectorCodec) PreferredFormat() int16 {
	return pgtype.TextFormatCode
}

func (TsVectorCodec) PlanEncode(m *pgtype.Map, oid uint32, format int16, value any) pgtype.EncodePlan {
	if format == pgtype.TextFormatCode {
		if _, ok := value.(TSVector); ok {
			return tsVectorTextEncodePlan{}
		}

		if _, ok := value.(string); ok {
			return tsVectorTextEncodePlan{}
		}
	}

	return nil
}

func (TsVectorCodec) PlanScan(m *pgtype.Map, oid uint32, format int16, target any) pgtype.ScanPlan {
	switch format {
	case pgtype.TextFormatCode:
		return tsVectorTextScanPlan{}
	case pgtype.BinaryFormatCode:
		return tsVectorBinaryScanPlan{}
	default:
		return nil
	}
}

func (TsVectorCodec) DecodeDatabaseSQLValue(m *pgtype.Map, oid uint32, format int16, src []byte) (driver.Value, error) {
	switch format {
	case pgtype.TextFormatCode:
		return string(src), nil
	default:
		return nil, errors.ErrUnsupported

	}
}

func (TsVectorCodec) DecodeValue(m *pgtype.Map, oid uint32, format int16, src []byte) (any, error) {
	switch format {
	case pgtype.TextFormatCode:
		return string(src), nil
	default:
		return nil, errors.ErrUnsupported
	}
}

/*
tsvector 示例: 'a':1,6,10 'on':5 'and':8 'ate':9A 'cat':3 'fat':2,11 'mat':7 'rat':12 'sat':4
每个词素字符串的最大长度为 2046 字节（不包括尾随的 null 字符）
词在解析时会被排序，并且仅写入一次。位置也会被排序并且仅写入一次。
由于某种原因，唯一性检查似乎仅对文本输入进行，而不对二进制输入进行...
文本格式: 如上所示。' 使用 '' 转义，\ 使用 \\ 转义。

二进制格式:
UInt32 词素数量
对于每个词素:
	词素文本（客户端编码），以 null 结尾
	UInt16 位置数量
	对于每个位置:
		UInt16 WordEntryPos，其中最高 2 位是权重，最低 14 位是位置（不能为 0）。
		权重 3,2,1,0 分别表示 A,B,C,D
*/

// toText 返回TSVector的文本格式表示
func (v *TSVector) toText() string {
	if len(v.Lexemes) == 0 {
		return ""
	}

	// 对 Lexemes 按 Text 排序
	sort.Slice(v.Lexemes, func(i, j int) bool {
		return v.Lexemes[i].Text < v.Lexemes[j].Text
	})

	var parts []string
	for _, lex := range v.Lexemes {
		// 转义词素文本
		escapedText := strings.ReplaceAll(strings.ReplaceAll(lex.Text, "\\", "\\\\"), "'", "''")

		// 处理位置信息
		if len(lex.Pos) > 0 {
			var posParts []string
			for _, pos := range lex.Pos {
				weight := ""
				// 映射权重值到字符
				switch pos.Weight {
				case 3:
					weight = "A"
				case 2:
					weight = "B"
				case 1:
					weight = "C"
				}

				// 格式化位置项，附加权重信息（如有）
				if weight != "" {
					posParts = append(posParts, fmt.Sprintf("%v%s", pos.Position, weight))
				} else {
					posParts = append(posParts, fmt.Sprintf("%v", pos.Position))
				}
			}
			// 组合词素与位置项
			parts = append(parts, fmt.Sprintf("'%s':%s", escapedText, strings.Join(posParts, ",")))
		}
	}

	// 返回组合后的字符串
	return strings.Join(parts, " ")
}

func (v *TSVector) fromBinary(data []byte) error {
	reader := bytes.NewReader(data)
	v.Lexemes = make([]Lexeme, 0)

	// 1. 读取lexemes数量 (UInt32)
	var lexemeCount uint32
	if err := binary.Read(reader, binary.BigEndian, &lexemeCount); err != nil {
		return fmt.Errorf("failed to read lexeme count: %v", err)
	}

	if lexemeCount == 0 {
		return nil
	}

	// 2. 逐个解析每个lexeme
	for i := 0; i < int(lexemeCount); i++ {
		// 2.1 解析以null结尾的lexeme字符串
		lexeme, err := readNullTerminatedString(reader)
		if err != nil {
			return fmt.Errorf("failed to read lexeme: %v", err)
		}

		// 2.2 读取lexeme对应的position数量 (UInt16)
		var posCount uint16
		if err := binary.Read(reader, binary.BigEndian, &posCount); err != nil {
			return fmt.Errorf("failed to read position count: %v", err)
		}

		// 2.3 解析所有positions
		positions := make([]LexemePos, 0, posCount)
		for j := 0; j < int(posCount); j++ {
			var wordEntryPos uint16
			if err := binary.Read(reader, binary.BigEndian, &wordEntryPos); err != nil {
				return fmt.Errorf("failed to read WordEntryPos: %v", err)
			}

			// 提取位置 (14位) 和权重 (2位)
			position := wordEntryPos & 0x3FFF
			if position == 0 {
				return fmt.Errorf("invalid position 0 for lexeme: %s", lexeme)
			}

			weight := uint8(wordEntryPos >> 14)
			positions = append(positions, LexemePos{
				Position: position,
				Weight:   weight,
			})
		}

		// 将解析的lexeme和对应的位置加入到map中
		v.Lexemes = append(v.Lexemes, Lexeme{
			Text: lexeme,
			Pos:  positions,
		})
	}

	return nil
}

// readNullTerminatedString 从字节流中读取以null终止的字符串
func readNullTerminatedString(reader *bytes.Reader) (string, error) {
	var strBytes []byte
	for {
		// 逐字节读取，直到遇到null字符
		b, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		if b == 0 {
			break
		}
		strBytes = append(strBytes, b)
	}
	return string(strBytes), nil
}
