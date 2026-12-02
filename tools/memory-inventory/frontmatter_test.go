package main

import "testing"

func TestParseFrontmatterValues(t *testing.T) {
	cases := []struct {
		name            string
		content         string
		wantDescription string
		wantType        string
	}{
		{
			name:            "description の中の # は本文として残す",
			content:         "---\nname: a\ndescription: PR #95 の対応で決めたこと\nmetadata:\n  type: project\n---\n",
			wantDescription: "PR #95 の対応で決めたこと",
			wantType:        "project",
		},
		{
			name:            "metadata の値の後ろのコメントは落とす",
			content:         "---\nname: a\ndescription: d\nmetadata:\n  type: user # 利用者の好み\n---\n",
			wantDescription: "d",
			wantType:        "user",
		},
		{
			name:            "引用符で囲んだ値は引用符を外す",
			content:         "---\nname: a\ndescription: \"引用: #1 と #2\"\nmetadata:\n  type: 'feedback'\n---\n",
			wantDescription: "引用: #1 と #2",
			wantType:        "feedback",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fm, _ := parseFrontmatter(c.content)
			if fm.top["description"] != c.wantDescription || fm.meta["type"] != c.wantType {
				t.Errorf("description = %q, type = %q, want %q, %q", fm.top["description"], fm.meta["type"], c.wantDescription, c.wantType)
			}
		})
	}
}
