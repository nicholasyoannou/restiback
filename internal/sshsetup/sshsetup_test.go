package sshsetup

import "testing"

func TestCheckRefusesCommandLineTricks(t *testing.T) {
	for _, bad := range []struct{ host, user string }{
		{"-oProxyCommand=calc", "me"}, {"host name", "me"}, {`host"`, "me"}, {"host", "-l"}, {"host", "a b"}, {"", "me"}, {"host", ""},
	} {
		if Check(bad.host, bad.user, 22) == nil {
			t.Errorf("accepted host %q user %q", bad.host, bad.user)
		}
	}
	for _, host := range []string{"u123.your-storagebox.de", "192.168.1.5", "2a01:4f8::1"} {
		if err := Check(host, "u123-sub1", 23); err != nil {
			t.Errorf("%s: %v", host, err)
		}
	}
}
