package main

import (
	"reflect"
	"strings"
	"testing"
)

// The ts and tsunion checks refuse a bad tag, and a refusal stops generation (review 4, finding 5): each planted
// tag below must be refused, by name.

type goodRow struct {
	Size  string   `ts:"ItemSize"`
	Sizes []string `ts:"ItemSize"`
}
type unknownList struct {
	Size string `ts:"NoSuchList"`
}
type listOnNumber struct {
	Size int `ts:"ItemSize"`
}

type unionHolder struct {
	One  any    `tsunion:"goodRow"`
	Many []any  `tsunion:"goodRow"`
	Bad  any    `tsunion:"NoSuchStruct"`
	Text string `tsunion:"goodRow"`
}

func TestTsTagChecksRefuseABadTag(t *testing.T) {
	known := map[string]bool{"ItemSize": true}
	if got, err := listTypesOf(known, []any{goodRow{}}); err != nil || len(got) != 1 || got[0] != "ItemSize" {
		t.Fatalf("a good tag: %v %v", got, err)
	}
	for _, c := range []struct {
		root  any
		words string
	}{
		{unknownList{}, `names "NoSuchList", which isn't a choice list's type`},
		{listOnNumber{}, "names a list but isn't text"},
	} {
		_, err := listTypesOf(known, []any{c.root})
		if err == nil || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%T: got %v, want a refusal saying %q", c.root, err, c.words)
		}
	}
}

func TestTsunionTagChecksRefuseABadTag(t *testing.T) {
	named := map[reflect.Type]bool{reflect.TypeOf(goodRow{}): true}
	ht := reflect.TypeOf(unionHolder{})
	field := func(name string) reflect.StructField {
		sf, _ := ht.FieldByName(name)
		return sf
	}
	for name, want := range map[string]string{"One": "goodRow", "Many": "(goodRow)[]"} {
		sf := field(name)
		if got, err := unionType(ht, sf, sf.Tag.Get("tsunion"), named); err != nil || got != want {
			t.Errorf("%s: got %q %v, want %q", name, got, err, want)
		}
	}
	for name, words := range map[string]string{
		"Bad":  `tsunion names "NoSuchStruct", which wire.ts doesn't write`,
		"Text": "tsunion is only for an `any` or a list of them",
	} {
		sf := field(name)
		if _, err := unionType(ht, sf, sf.Tag.Get("tsunion"), named); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: got %v, want a refusal saying %q", name, err, words)
		}
	}
}
