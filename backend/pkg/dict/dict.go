package dict

import (
	"sync"
)

type Item struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Sort  int    `json:"sort"`
}

type Dict struct {
	data sync.Map // map[typeCode][]Item
}

var defaultDict = &Dict{}

func Default() *Dict { return defaultDict }

func (d *Dict) Set(typeCode string, items []Item) {
	d.data.Store(typeCode, items)
}

func (d *Dict) Get(typeCode string) []Item {
	v, ok := d.data.Load(typeCode)
	if !ok {
		return nil
	}
	return v.([]Item)
}

func (d *Dict) GetLabel(typeCode, value string) string {
	items := d.Get(typeCode)
	for _, item := range items {
		if item.Value == value {
			return item.Label
		}
	}
	return value
}

func (d *Dict) Delete(typeCode string) {
	d.data.Delete(typeCode)
}

func (d *Dict) List() map[string][]Item {
	result := make(map[string][]Item)
	d.data.Range(func(key, value any) bool {
		result[key.(string)] = value.([]Item)
		return true
	})
	return result
}
