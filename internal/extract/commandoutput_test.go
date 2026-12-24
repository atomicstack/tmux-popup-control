package extract

import "testing"

func TestLastCommandOutput(t *testing.T) {
	tests := []struct {
		name    string
		flagged string
		want    string
		ok      bool
	}{
		{
			name: "the last finished command, up to the next prompt",
			flagged: "P $ echo first\nO first-1\n- first-2\nP $ ls /nope\n" +
				"O ls: /nope: No such file\n- second /tmp/second.txt\nP $\n- \n- \n",
			want: "ls: /nope: No such file\nsecond /tmp/second.txt\n",
			ok:   true,
		},
		{
			name:    "a command still running has output to the end",
			flagged: "P $ echo first\nO first-1\nP $ make\nO compiling\n- linking\n- \n",
			want:    "compiling\nlinking\n",
			ok:      true,
		},
		{
			name:    "wrapped lines are joined",
			flagged: "P $ cmd\nOW aaaa-wrap\nW ped-here\n- -end\n- next\nP $\n",
			want:    "aaaa-wrapped-here-end\nnext\n",
			ok:      true,
		},
		{
			name:    "text that looks like flags stays text, blank lines inside stay",
			flagged: "P $ cmd\nO - dash line\n- OP fake flags\n- \n-   indented\nP $\n",
			want:    "- dash line\nOP fake flags\n\n  indented\n",
			ok:      true,
		},
		{
			name:    "other flags beside the output mark",
			flagged: "PX $ cmd\nHOX link\n- tail\n",
			want:    "link\ntail\n",
			ok:      true,
		},
		{
			name:    "a command that printed nothing is skipped for the one before",
			flagged: "P $ echo hi\nO hi\nP $ cd /tmp\nOP $ true\nOP $\n- \n",
			want:    "hi\n",
			ok:      true,
		},
		{
			name:    "only commands that printed nothing",
			flagged: "P $ true\nOP $\n",
			ok:      false,
		},
		{
			name:    "no output mark at all",
			flagged: "- $ echo hi\n- hi\n- $\n",
			ok:      false,
		},
		{name: "empty capture", flagged: "", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := LastCommandOutput(tt.flagged)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("LastCommandOutput = %q, %v; want %q, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
