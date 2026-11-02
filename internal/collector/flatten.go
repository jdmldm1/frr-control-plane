package collector

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type jsonKind int

const (
	scalarKind jsonKind = iota
	objectKind
	arrayKind
)

type jsonValue struct {
	kind     jsonKind
	text     string
	keys     []string
	children []jsonValue
}

func readJSON(dec *json.Decoder) (jsonValue, error) {
	token, err := dec.Token()
	if err != nil {
		return jsonValue{}, err
	}
	switch t := token.(type) {
	case json.Delim:
		if t == '{' {
			return readObject(dec)
		}
		return readArray(dec)
	case nil:
		return jsonValue{}, nil
	default:
		return jsonValue{text: fmt.Sprint(t)}, nil
	}
}

func readObject(dec *json.Decoder) (jsonValue, error) {
	v := jsonValue{kind: objectKind}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return v, err
		}
		child, err := readJSON(dec)
		if err != nil {
			return v, err
		}
		v.keys = append(v.keys, key.(string))
		v.children = append(v.children, child)
	}
	_, err := dec.Token()
	return v, err
}

func readArray(dec *json.Decoder) (jsonValue, error) {
	v := jsonValue{kind: arrayKind}
	for dec.More() {
		child, err := readJSON(dec)
		if err != nil {
			return v, err
		}
		v.children = append(v.children, child)
	}
	_, err := dec.Token()
	return v, err
}

func (v jsonValue) child(key string) (jsonValue, bool) {
	for i, k := range v.keys {
		if k == key {
			return v.children[i], true
		}
	}
	return jsonValue{}, false
}

func (v jsonValue) depth() int {
	deepest := 0
	for _, c := range v.children {
		deepest = max(deepest, c.depth())
	}
	if v.kind == scalarKind {
		return 0
	}
	return deepest + 1
}

func (v jsonValue) hasScalar() bool {
	for _, c := range v.children {
		if c.kind == scalarKind {
			return true
		}
	}
	return false
}

// Containers of containers are descended; shallow objects with scalar fields are rows.
func (v jsonValue) isRecord() bool { return v.hasScalar() && v.depth() <= 2 }

var containerWords = map[string]bool{"peers": true, "neighbors": true, "bindings": true, "areas": true, "routes": true, "interfaces": true}

type record struct {
	order  []string
	values map[string]string
}

func (r *record) set(key, value string) {
	if _, exists := r.values[key]; !exists {
		r.order = append(r.order, key)
	}
	r.values[key] = value
}

type flattener struct {
	columns []string
	seen    map[string]bool
	rows    []*record
}

func (f *flattener) walk(v jsonValue, path []string, inArray bool) {
	switch {
	case v.kind == arrayKind:
		for _, c := range v.children {
			f.walk(c, path, true)
		}
	case v.kind == objectKind && (inArray || v.isRecord()):
		f.addRecord(v, path)
	case v.kind == objectKind:
		for i, c := range v.children {
			if c.kind != scalarKind {
				f.walk(c, append(path[:len(path):len(path)], v.keys[i]), false)
			}
		}
	}
}

func (f *flattener) addRecord(v jsonValue, path []string) {
	row := &record{values: map[string]string{}}
	f.fields(row, "", v, 0)
	if name := recordName(path, row.values); name != "" {
		row.set("name", name)
	}
	for _, k := range row.order {
		if !f.seen[k] {
			f.seen[k] = true
			f.columns = append(f.columns, k)
		}
	}
	f.rows = append(f.rows, row)
}

func (f *flattener) fields(row *record, prefix string, v jsonValue, depth int) {
	for i, c := range v.children {
		key := prefix + v.keys[i]
		switch {
		case c.kind == scalarKind:
			row.set(key, c.text)
		case c.kind == objectKind && depth < 2:
			f.fields(row, key+".", c, depth+1)
		case c.kind == arrayKind:
			row.set(key, summarizeArray(c))
		}
	}
}

func summarizeArray(v jsonValue) string {
	parts := make([]string, 0, len(v.children))
	for _, c := range v.children {
		if c.kind != scalarKind {
			return fmt.Sprintf("%d items", len(v.children))
		}
		parts = append(parts, c.text)
	}
	return strings.Join(parts, ", ")
}

func recordName(path []string, row map[string]string) string {
	var names []string
	for _, p := range path {
		if !containerWords[p] {
			names = append(names, p)
		}
	}
	if len(names) == 0 {
		return ""
	}
	for _, value := range row {
		if value == names[len(names)-1] {
			return ""
		}
	}
	return strings.Join(names, " / ")
}

// Flatten turns any FRR JSON output into columns and rows, keeping FRR's own field order.
func Flatten(data []byte, selectKey string) ([]string, [][]string, error) {
	root, err := readJSON(json.NewDecoder(bytes.NewReader(data)))
	if err != nil && err != io.EOF {
		return nil, nil, fmt.Errorf("flatten: %w", err)
	}
	if selectKey != "" {
		child, ok := root.child(selectKey)
		if !ok {
			return nil, nil, nil
		}
		root = child
	}
	f := &flattener{seen: map[string]bool{}}
	f.walk(root, nil, false)
	if len(f.rows) == 0 && root.kind == objectKind && root.hasScalar() {
		f.addRecord(root, nil)
	}
	columns := orderColumns(f.columns)
	rows := make([][]string, len(f.rows))
	for i, r := range f.rows {
		rows[i] = make([]string, len(columns))
		for j, c := range columns {
			rows[i][j] = r.values[c]
		}
	}
	return columns, rows, nil
}

func orderColumns(columns []string) []string {
	for i, c := range columns {
		if c == "name" {
			return append([]string{"name"}, append(columns[:i:i], columns[i+1:]...)...)
		}
	}
	return columns
}
