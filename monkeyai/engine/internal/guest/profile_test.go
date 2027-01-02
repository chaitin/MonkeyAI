package guest

import "testing"

func TestGuestWorkDir(t *testing.T) {
	for args, want := range map[string]string{"monkeyai.guest=1": "/workspace", "monkeyai.schema_version=2 monkeyai.guest=1": "/root", "monkeyai.schema_version=1": "/workspace"} {
		if got := workDir(args); got != want {
			t.Fatalf("%q: %s", args, got)
		}
	}
}

func TestGuestSchemaVersion(t *testing.T) {
	const args = "monkeyai.guest=1 monkeyai.environment=env-1 monkeyai.instance=instance-1 monkeyai.boot=boot-1 "
	for _, v := range []string{"1", "2", "0", "20", "bad"} {
		_, err := ParseBinding(args + "monkeyai.schema_version=" + v)
		if (err == nil) != (v == "1" || v == "2") {
			t.Fatal(v, err)
		}
	}
}
