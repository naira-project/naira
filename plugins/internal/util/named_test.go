package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseNamedValues(t *testing.T) {
	tests := []struct {
		input   string
		opts    NamedValuesOptions
		want    []NamedValue
		wantErr string
	}{
		{
			input: " a = 1 ,, b=https://x/?q=2 ",
			want: []NamedValue{
				{Name: "a", Value: "1"},
				{Name: "b", Value: "https://x/?q=2"},
			},
		},
		{
			input:   "a=1,b=2,a=3",
			wantErr: `duplicate name "a"`,
		},
		{
			input: "a=1,b=2,a=3",
			opts: NamedValuesOptions{
				AllowDuplicates: true,
			},
			want: []NamedValue{
				{Name: "a", Value: "1"},
				{Name: "b", Value: "2"},
				{Name: "a", Value: "3"},
			},
		},
		{
			input:   "a",
			wantErr: `invalid entry "a": must be in name=value format`,
		},
		{
			input:   "=1",
			wantErr: `invalid entry "=1": name and value must not be empty`,
		},
		// "a=":      `invalid entry "a=": name and value must not be empty`,
		{
			input:   "a=",
			wantErr: `invalid entry "a=": name and value must not be empty`,
		},
		{
			input:   "a/b=1",
			wantErr: `invalid name "a/b": must not contain '/'`,
		},
		{
			input:   "a=1,a=1",
			wantErr: `duplicate name "a"`,
		},
		{
			input:   "a=1,a=2",
			wantErr: `duplicate name "a"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseNamedValues(tt.input, tt.opts)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

}

func TestParseNamedValues_Invalid(t *testing.T) {
	tests := map[string]string{
		"a":       `invalid entry "a": must be in name=value format`,
		"=1":      `invalid entry "=1": name and value must not be empty`,
		"a=":      `invalid entry "a=": name and value must not be empty`,
		"a/b=1":   `invalid name "a/b": must not contain '/'`,
		"a=1,a=1": `duplicate name "a"`,
	}
	for raw, wantErr := range tests {
		t.Run(raw, func(t *testing.T) {
			_, err := ParseNamedValues(raw, NamedValuesOptions{})
			assert.ErrorContains(t, err, wantErr)
		})
	}
}
