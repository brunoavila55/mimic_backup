package vendors

import (
	"strings"
	"testing"
)

func TestNormalizeConfigIsIdempotentAndStripsFraming(t *testing.T) {
	huaweiOld := strings.Join([]string{
		"Info: The max number of VTY users is 5, and the number",
		"      of current VTY users on line is 1.",
		"      The current login time is 2026-12-24 13:35:21.",
		"<LAB-huawei>screen-length 0 temporary",
		"Info: The configuration takes effect on the current user terminal interface only.",
		"<LAB-huawei>display current-configuration",
		"!Software Version V200R019C10SPC500",
		"#",
		"sysname LAB-huawei",
		"#",
		"header login information %",
		"Aviso: display current-configuration",
		"return",
		"<LAB-huawei>",
		"%",
		"#",
		"interface GigabitEthernet0/0/1",
		" description Error: Unrecognized command",
		"#",
		"return",
		"<LAB-huawei>",
	}, "\r\n")

	huaweiWant := strings.Join([]string{
		"!Software Version V200R019C10SPC500",
		"#",
		"sysname LAB-huawei",
		"#",
		"header login information %",
		"Aviso: display current-configuration",
		"return",
		"<LAB-huawei>",
		"%",
		"#",
		"interface GigabitEthernet0/0/1",
		" description Error: Unrecognized command",
		"#",
		"return",
	}, "\r\n")

	ciscoOld := strings.Join([]string{
		"User Access Verification",
		"Last login: Thu Dec 24 13:35:21 2026 from 198.51.100.5",
		"SW-CORE-01#terminal length 0",
		"SW-CORE-01#show running-config",
		"Building configuration...",
		"",
		"Current configuration : 412 bytes",
		"!",
		"! Last configuration change at 13:00:00 UTC Thu Dec 24 2026",
		"! NVRAM config last updated at 13:00:05 UTC Thu Dec 24 2026",
		"!",
		"version 15.2",
		"hostname SW-CORE-01",
		"banner motd ^C",
		"SW-CORE-01#show running-config",
		"end",
		"SW-CORE-01#",
		"^C",
		"interface GigabitEthernet0/1",
		" description % Invalid input detected at '^' marker.",
		"!",
		"end",
		"SW-CORE-01#",
	}, "\r\n")

	ciscoWant := strings.Join([]string{
		"Building configuration...",
		"",
		"Current configuration : 412 bytes",
		"!",
		"!",
		"version 15.2",
		"hostname SW-CORE-01",
		"banner motd ^C",
		"SW-CORE-01#show running-config",
		"end",
		"SW-CORE-01#",
		"^C",
		"interface GigabitEthernet0/1",
		" description % Invalid input detected at '^' marker.",
		"!",
		"end",
	}, "\r\n")

	ciscoEchoOff := strings.Join([]string{
		"Last login: Thu Dec 24 13:35:21 2026",
		"SW-CORE-01#",
		"SW-CORE-01#Building configuration...",
		"!",
		"hostname SW-CORE-01",
		"!",
		"end",
		"SW-CORE-01#",
	}, "\r\n")

	ciscoEchoOffWant := strings.Join([]string{
		"Building configuration...",
		"!",
		"hostname SW-CORE-01",
		"!",
		"end",
	}, "\r\n")

	nxosOld := strings.Join([]string{
		"Cisco Nexus Operating System (NX-OS) Software",
		"N9K-01# terminal length 0",
		"N9K-01# show running-config",
		"!Command: show running-config",
		"version 9.3(8)",
		"hostname N9K-01",
		"interface Ethernet1/1",
		"  no shutdown",
		"N9K-01# ",
	}, "\r\n")

	nxosWant := strings.Join([]string{
		"!Command: show running-config",
		"version 9.3(8)",
		"hostname N9K-01",
		"interface Ethernet1/1",
		"  no shutdown",
	}, "\r\n")

	mikrotikRaw := "# 2026-12-24 03:00:00 by RouterOS 7.15.3\r\n# model = CCR2004\r\n/interface bridge\r\nadd name=lan comment=\"not enough permissions\"\r\n"
	mikrotikWant := "/interface bridge\r\nadd name=lan comment=\"not enough permissions\""

	juniperRaw := "## Last changed: 2026-12-24\nsystem {\n    host-name mx-01;\n}\ninterfaces {\n    ge-0/0/0 { description \"error: unknown command\"; }\n}\n"
	juniperWant := "system {\n    host-name mx-01;\n}\ninterfaces {\n    ge-0/0/0 { description \"error: unknown command\"; }\n}"

	cases := []struct {
		name   string
		driver Driver
		in     string
		want   string
	}{
		{"huawei_old_with_login_and_banner", &HuaweiDriver{}, huaweiOld, huaweiWant},
		{"cisco_old_with_login_and_banner", &CiscoDriver{}, ciscoOld, ciscoWant},
		{"cisco_echo_off_glued_prompt", &CiscoDriver{}, ciscoEchoOff, ciscoEchoOffWant},
		{"cisco_nxos_without_end", &CiscoDriver{}, nxosOld, nxosWant},
		{"mikrotik", &MikroTikDriver{}, mikrotikRaw, mikrotikWant},
		{"juniper", &JuniperDriver{}, juniperRaw, juniperWant},
		{"uncertain_boundary_keeps_all", &CiscoDriver{}, "custom line 1\ncustom line 2", "custom line 1\ncustom line 2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first := tc.driver.NormalizeConfig(tc.in)
			if first != tc.want {
				t.Fatalf("first NormalizeConfig mismatch:\ngot:\n%q\nwant:\n%q", first, tc.want)
			}
			second := tc.driver.NormalizeConfig(first)
			if second != first {
				t.Fatalf("NormalizeConfig is not idempotent:\nfirst:\n%q\nsecond:\n%q", first, second)
			}
		})
	}
}

func TestVendorErrorOutputDetection(t *testing.T) {
	errorCases := []struct {
		name   string
		driver ErrorOutputDetector
		norm   Driver
		raw    string
	}{
		{"cisco_invalid_input_caret", &CiscoDriver{}, &CiscoDriver{}, "SW>show running-config\r\n          ^\r\n% Invalid input detected at '^' marker.\r\nSW>"},
		{"cisco_incomplete", &CiscoDriver{}, &CiscoDriver{}, "% Incomplete command."},
		{"cisco_ambiguous", &CiscoDriver{}, &CiscoDriver{}, "% Ambiguous command:  \"show running-config\""},
		{"cisco_unknown", &CiscoDriver{}, &CiscoDriver{}, "% Unknown command or computer name"},
		{"cisco_auth_failed", &CiscoDriver{}, &CiscoDriver{}, "% Command authorization failed."},
		{"cisco_auth_failed_no_percent", &CiscoDriver{}, &CiscoDriver{}, "Command authorization failed."},
		{"huawei_unrecognized", &HuaweiDriver{}, &HuaweiDriver{}, "<LAB-huawei>display current-configuration\r\n          ^\r\nError: Unrecognized command found at '^' position.\r\n<LAB-huawei>"},
		{"huawei_no_permission", &HuaweiDriver{}, &HuaweiDriver{}, "Error: You do not have permission to run the command."},
		{"mikrotik_bad_command", &MikroTikDriver{}, &MikroTikDriver{}, "bad command name export (line 1 column 2)\n"},
		{"mikrotik_permissions", &MikroTikDriver{}, &MikroTikDriver{}, "# 2026-12-24 by RouterOS 7.15\nnot enough permissions\n"},
		{"juniper_error", &JuniperDriver{}, &JuniperDriver{}, "error: unknown command: configuration\n"},
		{"juniper_unknown_command", &JuniperDriver{}, &JuniperDriver{}, "unknown command.\n"},
	}

	for _, tc := range errorCases {
		t.Run("error/"+tc.name, func(t *testing.T) {
			normalized := tc.norm.NormalizeConfig(tc.raw)
			if !tc.driver.IsErrorOutput(normalized) {
				t.Fatalf("expected error output to be rejected: %q", normalized)
			}
		})
	}

	validCases := []struct {
		name   string
		driver ErrorOutputDetector
		norm   Driver
		raw    string
	}{
		{
			"cisco_description_and_banner_with_error_words",
			&CiscoDriver{}, &CiscoDriver{},
			"hostname R1\nbanner motd ^C\n% Invalid input detected at '^' marker.\n% Command authorization failed.\n^C\ninterface Gi0/1\n description % Unknown command\nend",
		},
		{
			"huawei_description_and_header_with_error_words",
			&HuaweiDriver{}, &HuaweiDriver{},
			"#\nsysname SW1\n#\nheader login information %\nError: You do not have permission\n%\ninterface Gi0/0/1\n description Error: Unrecognized command\n#\nreturn",
		},
		{
			"mikrotik_comment_with_error_words",
			&MikroTikDriver{}, &MikroTikDriver{},
			"/interface ethernet\nset ether1 comment=\"bad command name / not enough permissions\"\n",
		},
		{
			"juniper_description_with_error_words",
			&JuniperDriver{}, &JuniperDriver{},
			"interfaces {\n    ge-0/0/0 {\n        description \"error: unknown command\";\n    }\n}\n",
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			normalized := tc.norm.NormalizeConfig(tc.raw)
			if tc.driver.IsErrorOutput(normalized) {
				t.Fatalf("valid config was falsely flagged as device error: %q", normalized)
			}
		})
	}
}

func TestNXOSClockIsNotAChange(t *testing.T) {
	d := &CiscoDriver{}
	text := func(now string) string {
		return "!Command: show running-config\n!Running configuration last done at: " + now + "\n!Time: " + now + "\n\nversion 9.3(5)\nhostname SW\n"
	}
	a, b := d.NormalizeConfig(text("Tue Jan  2 02:00:00 2026")), d.NormalizeConfig(text("Wed Jan  3 02:00:00 2026"))
	if a != b || !strings.Contains(a, "hostname SW") {
		t.Fatalf("%q\n%q", a, b)
	}
}

func TestHillstoneNormalizeConfig(t *testing.T) {
	d := &HillstoneDriver{}
	capture := func(counter string) string {
		return "cgnat-lab# terminal length 0\r\ncgnat-lab# terminal width 512\r\ncgnat-lab# show configuration running\r\n" +
			"Building configuration.\r\nRunning configuration:\r\n# global configuration version: " + counter + "\r\n# configuration sequence number: " + counter + "\r\n" +
			"!\r\nVersion 5.5R10\r\n\r\nhostname \"cgnat-lab\"\r\n  snatrule id 1 from \x08\x08  \x08\x08address-book \"POOL\"\r\n\r\nEnd\r\ncgnat-lab# "
	}
	got := d.NormalizeConfig(capture("83"))
	want := "!\nVersion 5.5R10\n\nhostname \"cgnat-lab\"\n  snatrule id 1 from address-book \"POOL\"\n\nEnd"
	if strings.ReplaceAll(got, "\r", "") != want {
		t.Fatalf("got %q", got)
	}
	if d.NormalizeConfig(capture("84")) != got || d.NormalizeConfig(got) != got {
		t.Fatal("counters changed the configuration, or it is not idempotent")
	}
	if d.IsErrorOutput(got) || !d.IsErrorOutput("              ^-----unrecognized keyword running") {
		t.Fatal("error output not told apart from a configuration")
	}
}
