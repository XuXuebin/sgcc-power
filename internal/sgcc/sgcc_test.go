package sgcc

import "testing"

func TestSM2KeyDefaultsAndOverrideValidation(t *testing.T) {
	t.Setenv("SGCC_SM2_PUBLIC", "")
	t.Setenv("SGCC_SM2_PRIVATE", "")
	pk, err := nativePublicKey()
	if err != nil || pk == nil {
		t.Fatalf("nativePublicKey() expected valid default key, got pk=%v err=%v", pk, err)
	}
	if got := nativeSM2PrivateKeyHex(); len(got) != 64 {
		t.Fatalf("nativeSM2PrivateKeyHex() len = %d, want 64", len(got))
	}

	t.Setenv("SGCC_SM2_PUBLIC", "invalid")
	if _, err := nativePublicKey(); err == nil {
		t.Fatalf("nativePublicKey() expected error for invalid SGCC_SM2_PUBLIC override")
	}

	t.Setenv("SGCC_SM2_PRIVATE", "zz")
	if _, err := nativeDecryptRespKey("00"); err == nil {
		t.Fatalf("nativeDecryptRespKey() expected error for invalid SGCC_SM2_PRIVATE override")
	}
}

func TestNormalizePowerCutType(t *testing.T) {
	cases := map[string]string{
		"计划停电":   "计划检修",
		"故障停电":   "故障抢修",
		"临时日前停电": "临时检修",
		"临时停电":   "临时检修",
		" 检修停电 ": "检修停电",
		"":       "",
	}
	for in, want := range cases {
		if got := normalizePowerCutType(in); got != want {
			t.Errorf("normalizePowerCutType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParsePowerCuts(t *testing.T) {
	biz := map[string]any{
		"consNoListInput": []any{
			map[string]any{
				"consNo": "10001",
				"powerCutList": []any{
					map[string]any{
						"poweroffId":   "off-1",
						"powerType":    "计划停电",
						"startTime":    "2026-12-18 08:00",
						"stopTime":     "2026-12-18 17:00",
						"powerRange":   "XX小区1-3号楼",
						"powerArea":    "朝阳区",
						"powerCause":   "设备检修",
						"powerCircuit": "10kV XX线",
					},
					map[string]any{
						// Empty cut must be skipped.
						"poweroffId": "empty",
					},
				},
			},
			map[string]any{
				"consNo":       "10002",
				"powerCutList": []any{},
			},
			map[string]any{
				// Missing consNo must be skipped.
				"powerCutList": []any{map[string]any{"powerType": "故障停电"}},
			},
		},
	}

	got := parsePowerCuts(biz)
	if len(got) != 1 {
		t.Fatalf("len(parsePowerCuts) = %d, want 1", len(got))
	}
	cuts := got["10001"]
	if len(cuts) != 1 {
		t.Fatalf("len(cuts[10001]) = %d, want 1", len(cuts))
	}
	if cuts[0].Type != "计划检修" || cuts[0].ID != "off-1" || cuts[0].Range != "XX小区1-3号楼" {
		t.Fatalf("unexpected cut parsed: %+v", cuts[0])
	}
	if len(parsePowerCuts(nil)) != 0 {
		t.Fatalf("parsePowerCuts(nil) expected empty map")
	}
}

func TestParsePaymentRecords(t *testing.T) {
	biz := map[string]any{
		"data": map[string]any{
			"payList": []any{
				map[string]any{
					"payDate":     "2026-12-01 10:20:30",
					"rcvAmt":      "200.00",
					"remark":      "",
					"payModeName": "支付宝",
					"typeName":    "购电",
					"totalRepAmt": "10.00",
					"totalDedAmt": "25.50",
					"meterAmt":    "184.50",
				},
				map[string]any{
					"payDate":     "2026-11-05",
					"rcvAmt":      100.5,
					"remark":      "微信缴费",
					"payModeName": "微信",
					"penalty":     "3.20",
				},
				map[string]any{
					// Empty row skipped.
					"payDate": "",
					"rcvAmt":  0,
				},
			},
		},
	}

	got := parsePaymentRecords(biz)
	if len(got) != 2 {
		t.Fatalf("len(parsePaymentRecords) = %d, want 2", len(got))
	}
	if got[0].Mode != "支付宝" || got[0].Amount != 200.0 || got[0].MeterAmt != 184.5 || got[0].DedAmt != 25.5 || got[0].RepAmt != 10.0 {
		t.Fatalf("unexpected record[0]: %+v", got[0])
	}
	if got[1].Mode != "微信缴费" || got[1].Penalty != 3.2 {
		t.Fatalf("unexpected record[1]: %+v", got[1])
	}
	if len(parsePaymentRecords(nil)) != 0 {
		t.Fatalf("parsePaymentRecords(nil) expected empty slice")
	}
}
