package orm

import (
	"reflect"
	"unsafe"

	"Printf/backend_template/pkg/postgres"
)

// UnsafeField 使用unsafe获取结构体字段值
func UnsafeField(v interface{}, fieldName string) interface{} {
	val := reflect.ValueOf(v)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	field := val.FieldByName(fieldName)
	if !field.IsValid() {
		return nil
	}

	// 获取字段的unsafe指针
	fieldPtr := unsafe.Pointer(field.UnsafeAddr())

	// 根据字段类型返回对应的值
	switch field.Kind() {
	case reflect.Int:
		return *(*int)(fieldPtr)
	case reflect.Int8:
		return *(*int8)(fieldPtr)
	case reflect.Int16:
		return *(*int16)(fieldPtr)
	case reflect.Int32:
		return *(*int32)(fieldPtr)
	case reflect.Int64:
		return *(*int64)(fieldPtr)
	case reflect.Uint:
		return *(*uint)(fieldPtr)
	case reflect.Uint8:
		return *(*uint8)(fieldPtr)
	case reflect.Uint16:
		return *(*uint16)(fieldPtr)
	case reflect.Uint32:
		return *(*uint32)(fieldPtr)
	case reflect.Uint64:
		return *(*uint64)(fieldPtr)
	case reflect.Float32:
		return *(*float32)(fieldPtr)
	case reflect.Float64:
		return *(*float64)(fieldPtr)
	case reflect.Bool:
		return *(*bool)(fieldPtr)
	case reflect.String:
		return *(*string)(fieldPtr)
	default:
		return field.Interface()
	}
}

// UnsafeSetField 使用unsafe设置结构体字段值
func UnsafeSetField(v interface{}, fieldName string, value interface{}) {
	val := reflect.ValueOf(v)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	field := val.FieldByName(fieldName)
	if !field.IsValid() || !field.CanSet() {
		return
	}

	// 获取字段的unsafe指针
	fieldPtr := unsafe.Pointer(field.UnsafeAddr())

	// 根据字段类型设置对应的值
	switch field.Kind() {
	case reflect.Int:
		*(*int)(fieldPtr) = value.(int)
	case reflect.Int8:
		*(*int8)(fieldPtr) = value.(int8)
	case reflect.Int16:
		*(*int16)(fieldPtr) = value.(int16)
	case reflect.Int32:
		*(*int32)(fieldPtr) = value.(int32)
	case reflect.Int64:
		*(*int64)(fieldPtr) = value.(int64)
	case reflect.Uint:
		*(*uint)(fieldPtr) = value.(uint)
	case reflect.Uint8:
		*(*uint8)(fieldPtr) = value.(uint8)
	case reflect.Uint16:
		*(*uint16)(fieldPtr) = value.(uint16)
	case reflect.Uint32:
		*(*uint32)(fieldPtr) = value.(uint32)
	case reflect.Uint64:
		*(*uint64)(fieldPtr) = value.(uint64)
	case reflect.Float32:
		*(*float32)(fieldPtr) = value.(float32)
	case reflect.Float64:
		*(*float64)(fieldPtr) = value.(float64)
	case reflect.Bool:
		*(*bool)(fieldPtr) = value.(bool)
	case reflect.String:
		*(*string)(fieldPtr) = value.(string)
	default:
		field.Set(reflect.ValueOf(value))
	}
}

// UnsafeGetStructFieldOffset 获取结构体字段的偏移量
func UnsafeGetStructFieldOffset(typ reflect.Type, fieldName string) uintptr {
	field, ok := typ.FieldByName(fieldName)
	if !ok {
		return 0
	}
	return field.Offset
}

// UnsafeGetStructFieldType 获取结构体字段的类型
func UnsafeGetStructFieldType(typ reflect.Type, fieldName string) reflect.Type {
	field, ok := typ.FieldByName(fieldName)
	if !ok {
		return nil
	}
	return field.Type
}

// UnsafeGetStructFieldTag 获取结构体字段的标签
func UnsafeGetStructFieldTag(typ reflect.Type, fieldName string, tagName string) string {
	field, ok := typ.FieldByName(fieldName)
	if !ok {
		return ""
	}
	return field.Tag.Get(tagName)
}

// UnsafeGetPrimaryKeyValue 使用unsafe快速获取主键值
func UnsafeGetPrimaryKeyValue(data interface{}, schema *postgres.TableSchema) interface{} {
	if schema.PrimaryKey == nil {
		return nil
	}

	val := reflect.ValueOf(data)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	fieldPtr := unsafe.Add(val.Addr().UnsafePointer(), schema.PrimaryKey.Offset)

	// 根据主键类型返回对应的值
	switch schema.PrimaryKey.GoType.Kind() {
	case reflect.Int:
		return *(*int)(fieldPtr)
	case reflect.Int8:
		return *(*int8)(fieldPtr)
	case reflect.Int16:
		return *(*int16)(fieldPtr)
	case reflect.Int32:
		return *(*int32)(fieldPtr)
	case reflect.Int64:
		return *(*int64)(fieldPtr)
	case reflect.Uint:
		return *(*uint)(fieldPtr)
	case reflect.Uint8:
		return *(*uint8)(fieldPtr)
	case reflect.Uint16:
		return *(*uint16)(fieldPtr)
	case reflect.Uint32:
		return *(*uint32)(fieldPtr)
	case reflect.Uint64:
		return *(*uint64)(fieldPtr)
	case reflect.String:
		return *(*string)(fieldPtr)
	default:
		// 对于复杂类型，回退到reflect
		field := val.FieldByName(schema.PrimaryKey.GoName)
		return field.Interface()
	}
}

// UnsafeSetPrimaryKeyValue 使用unsafe快速设置主键值
func UnsafeSetPrimaryKeyValue(data interface{}, schema *postgres.TableSchema, value interface{}) {
	if schema.PrimaryKey == nil {
		return
	}

	val := reflect.ValueOf(data)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	pkFieldPtr := unsafe.Add(val.Addr().UnsafePointer(), schema.PrimaryKey.Offset)

	// 根据主键类型设置对应的值
	switch schema.PrimaryKey.GoType.Kind() {
	case reflect.Int:
		*(*int)(pkFieldPtr) = value.(int)
	case reflect.Int8:
		*(*int8)(pkFieldPtr) = value.(int8)
	case reflect.Int16:
		*(*int16)(pkFieldPtr) = value.(int16)
	case reflect.Int32:
		*(*int32)(pkFieldPtr) = value.(int32)
	case reflect.Int64:
		*(*int64)(pkFieldPtr) = value.(int64)
	case reflect.Uint:
		*(*uint)(pkFieldPtr) = value.(uint)
	case reflect.Uint8:
		*(*uint8)(pkFieldPtr) = value.(uint8)
	case reflect.Uint16:
		*(*uint16)(pkFieldPtr) = value.(uint16)
	case reflect.Uint32:
		*(*uint32)(pkFieldPtr) = value.(uint32)
	case reflect.Uint64:
		*(*uint64)(pkFieldPtr) = value.(uint64)
	case reflect.String:
		*(*string)(pkFieldPtr) = value.(string)
	default:
		// 对于复杂类型，回退到reflect
		field := val.FieldByName(schema.PrimaryKey.GoName)
		field.Set(reflect.ValueOf(value))
	}
}

// UnsafeExtractFieldValues 使用unsafe快速提取多个字段的值
func UnsafeExtractFieldValues(data interface{}, schema *postgres.TableSchema, fieldNames []string) map[string]interface{} {
	result := make(map[string]interface{})

	val := reflect.ValueOf(data)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	for _, fieldName := range fieldNames {
		field, ok := schema.ColumnToField[fieldName]
		if !ok {
			continue
		}

		fieldPtr := unsafe.Add(val.Addr().UnsafePointer(), field.Offset)

		// 根据字段类型提取值
		switch field.GoType.Kind() {
		case reflect.Int:
			result[fieldName] = *(*int)(fieldPtr)
		case reflect.Int8:
			result[fieldName] = *(*int8)(fieldPtr)
		case reflect.Int16:
			result[fieldName] = *(*int16)(fieldPtr)
		case reflect.Int32:
			result[fieldName] = *(*int32)(fieldPtr)
		case reflect.Int64:
			result[fieldName] = *(*int64)(fieldPtr)
		case reflect.Uint:
			result[fieldName] = *(*uint)(fieldPtr)
		case reflect.Uint8:
			result[fieldName] = *(*uint8)(fieldPtr)
		case reflect.Uint16:
			result[fieldName] = *(*uint16)(fieldPtr)
		case reflect.Uint32:
			result[fieldName] = *(*uint32)(fieldPtr)
		case reflect.Uint64:
			result[fieldName] = *(*uint64)(fieldPtr)
		case reflect.Float32:
			result[fieldName] = *(*float32)(fieldPtr)
		case reflect.Float64:
			result[fieldName] = *(*float64)(fieldPtr)
		case reflect.Bool:
			result[fieldName] = *(*bool)(fieldPtr)
		case reflect.String:
			result[fieldName] = *(*string)(fieldPtr)
		default:
			// 对于复杂类型，回退到reflect
			fieldVal := val.FieldByName(field.GoName)
			result[fieldName] = fieldVal.Interface()
		}
	}

	return result
}
