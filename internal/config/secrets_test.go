package config

import (
	"reflect"
	"regexp"
	"slices"
	"testing"
)

// Every setting that looks like a secret has to be in Secrets.
func TestSecrets(t *testing.T) {
	st := Settings{}
	st.Indexers.Torznab = make([]Torznab, 1)
	st.Notify.Webhooks = make([]Webhook, 1)
	secret := regexp.MustCompile(`(?i)key$|password|token|secret`)
	var want []string
	var fill func(v reflect.Value, name string)
	fill = func(v reflect.Value, name string) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				fill(v.Field(i), name+"."+v.Type().Field(i).Name)
			}
		case reflect.Slice:
			for i := range v.Len() {
				fill(v.Index(i), name)
			}
		case reflect.String:
			if secret.MatchString(name) {
				v.SetString(name)
				want = append(want, name)
			}
		}
	}
	fill(reflect.ValueOf(&st).Elem(), "")
	if len(want) < 8 {
		t.Fatalf("only found %v", want)
	}
	for _, w := range want {
		if !slices.Contains(st.Secrets(), w) {
			t.Errorf("%s is not in Secrets", w)
		}
	}
}
