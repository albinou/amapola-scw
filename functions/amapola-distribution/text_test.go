package handler

import (
	"reflect"
	"testing"
)

func TestDescriptionItems(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "november list",
			in:   `<u></u><u></u><ul><li>🥬 paniers légumes</li><li>🥔 pommes de terre </li><li>🍞 pain</li></ul><u></u><u></u>`,
			want: []string{"🥬 paniers légumes", "🥔 pommes de terre", "🍞 pain"},
		},
		{
			name: "nested spans",
			in:   `<ul><li><span><span>🥚 œufs (</span></span>10 <span><span>œufs par</span></span> part)</li></ul>`,
			want: []string{"🥚 œufs (10 œufs par part)"},
		},
		{
			name: "br splits item",
			in:   `<ul><li>paniers<br>légumes</li></ul>`,
			want: []string{"paniers", "légumes"},
		},
		{
			name: "entities",
			in:   `<ul><li>paniers&nbsp;légumes &amp; pain</li></ul>`,
			want: []string{"paniers légumes & pain"},
		},
		{
			name: "plain text unsupported",
			in:   "- paniers légumes\n- œufs",
			want: []string{},
		},
		{
			name: "paragraph unsupported",
			in:   `<p>Pot de 19 à 21 heures !</p>`,
			want: []string{},
		},
		{
			name: "empty",
			in:   ``,
			want: []string{},
		},
		{
			name: "tags only",
			in:   `<u></u><u></u>`,
			want: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DescriptionItems(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("DescriptionItems() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
