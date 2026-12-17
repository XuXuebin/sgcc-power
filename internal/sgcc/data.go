package sgcc

import (
	"fmt"
	"strings"
	"time"
)

func (c *Client) nativeCall(path string, body map[string]any) (map[string]any, error) {
	if c.acc.Token == "" {
		return nil, fmt.Errorf("还没有登录国网账号")
	}
	resp, err := c.nativeAPIH(path, body, false, c.acc.Token)
	if err != nil {
		return nil, err
	}
	rc, msg, biz := nativeBiz(resp)
	top := Str(resp["message"])
	if strings.Contains(top, "登录状态已失效") || strings.Contains(msg, "登录状态已失效") ||
		isLoginExpiredCode(rc) {
		return nil, ErrLoginExpired
	}
	if rc != "" && rc != "0000" {
		if msg == "" {
			msg = top
		}
		return nil, friendlyBizError(rc, msg)
	}
	if biz == nil {
		if data, ok := resp["data"].(map[string]any); ok {
			return data, nil
		}
		return resp, nil
	}
	return biz, nil
}

func (c *Client) nativeBodyA(quInfo map[string]any) map[string]any {
	return map[string]any{
		"token":   c.acc.Token,
		"quInfo":  quInfo,
		"uscInfo": nativeUSC(c.AssocID(), "127.0.0.1"),
	}
}

// Household is one 户号 bound to the account.
type Household struct {
	ConsNo    string `json:"cons_no"`
	ConsNoDst string `json:"cons_no_dst"`
	ConsName  string `json:"cons_name"`
	ProNo     string `json:"pro_no"`
	ElecType  string `json:"elec_type"`
	OrgNo     string `json:"org_no"`
}

// HouseholdInfo is a bound household plus summary fields from the list endpoint.
type HouseholdInfo struct {
	Household
	SumMoney  float64
	TotalPq   float64
	ConsType  string
	IsDefault bool
}

// DailyUsage is one day of metered consumption.
type DailyUsage struct {
	Date   string  `json:"date"`
	Total  float64 `json:"total"`
	Valley float64 `json:"valley"`
	Flat   float64 `json:"flat"`
	Peak   float64 `json:"peak"`
	Tip    float64 `json:"tip"`
}

// Monthly is one settled monthly bill.
type Monthly struct {
	YM  string  `json:"ym"`
	Fee float64 `json:"fee"`
	Pq  float64 `json:"pq"`
}

// PowerCut is one household-level power outage notice from c8/f04.
type PowerCut struct {
	ID        string `json:"id,omitempty"`
	Type      string `json:"type"`
	StartTime string `json:"start_time,omitempty"`
	StopTime  string `json:"stop_time,omitempty"`
	Range     string `json:"range,omitempty"`
	Area      string `json:"area,omitempty"`
	Cause     string `json:"cause,omitempty"`
	Circuit   string `json:"circuit,omitempty"`
}

// PaymentRecord is one payment/recharge entry from c12/f01.
type PaymentRecord struct {
	PayDate  string  `json:"pay_date"`
	Amount   float64 `json:"amount"`
	Mode     string  `json:"mode,omitempty"`
	TypeName string  `json:"type_name,omitempty"`
	Penalty  float64 `json:"penalty,omitempty"`
	RepAmt   float64 `json:"rep_amt,omitempty"`
	DedAmt   float64 `json:"ded_amt,omitempty"`
	MeterAmt float64 `json:"meter_amt,omitempty"`
}

// ConsList returns all households bound to the account.
func (c *Client) ConsList() ([]HouseholdInfo, error) {
	biz, err := c.nativeCall("/emss-uia-bind-front/member/uc15/c1/f02", c.nativeBodyA(map[string]any{
		"mobile": "mobile", "provinceId": "", "powerType": "", "userId": c.acc.UserID,
	}))
	if err != nil {
		return nil, err
	}
	return parsePowerUserList(biz), nil
}

func parsePowerUserList(biz map[string]any) []HouseholdInfo {
	list := findList(biz, "powerUserList")
	var out []HouseholdInfo
	for _, item := range list {
		m, _ := item.(map[string]any)
		if m == nil || Str(m["consNo"]) == "" {
			continue
		}
		pro := FirstNonEmpty(Str(m["proNo"]), Str(m["provinceId"]), Str(m["proCode"]))
		elecType := FirstNonEmpty(Str(m["elecType"]), Str(m["constType"]), Str(m["elecTypeCode"]))
		out = append(out, HouseholdInfo{
			Household: Household{
				ConsNo:    FirstNonEmpty(Str(m["powerUserNo"]), Str(m["consNo"])),
				ConsNoDst: FirstNonEmpty(Str(m["consNo_dst"]), Str(m["powerUserNo_dst"]), Str(m["consNoDst"]), Str(m["consNoSrc"])),
				ConsName:  FirstNonEmpty(Str(m["consName_dst"]), plainName(Str(m["consName"]))),
				ProNo:     pro,
				ElecType:  elecType,
				OrgNo:     FirstNonEmpty(Str(m["orgNo"]), pro),
			},
			SumMoney:  Num(m["sumMoney"]),
			TotalPq:   Num(m["totalPq"]),
			ConsType:  dailyConsType(elecType, pro),
			IsDefault: Str(m["isDefault"]) == "1" || Str(m["isDefault"]) == "true",
		})
	}
	return out
}

func findList(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	if list, ok := m[key].([]any); ok {
		return list
	}
	for _, sub := range []string{"userInfo", "data", "bizrt"} {
		if inner, ok := m[sub].(map[string]any); ok {
			if list := findList(inner, key); list != nil {
				return list
			}
		}
	}
	return nil
}

func plainName(s string) string {
	if strings.Contains(s, ":osg-") || strings.HasPrefix(s, "99:") {
		return ""
	}
	return s
}

func dailyConsType(elecType, proNo string) string {
	if elecType == "04" || (elecType == "02" && proNo == "11102") {
		return "02"
	}
	return "01"
}

func checkRtnCode(biz map[string]any) error {
	code := FirstNonEmpty(Str(biz["rtnCode"]), Str(biz["returnCode"]))
	if code != "" && code != "0" && code != "1" && code != "0000" && code != "000000" {
		msg := FirstNonEmpty(Str(biz["rtnMsg"]), Str(biz["returnMsg"]))
		return friendlyBizError(code, msg)
	}
	return nil
}

// Balance queries c16/f01 home-card balance for one household.
func (c *Client) Balance(h Household) (map[string]any, error) {
	data := map[string]any{
		"srvCode": "", "serialNo": "", "channelCode": "0902",
		"funcCode": "A1007200", "acctId": c.acc.UserID,
		"userName": "acctid01", "promotType": "1", "promotCode": "1",
		"userAccountId": c.acc.UserID,
		"list": []any{map[string]any{
			"consNoSrc": FirstNonEmpty(h.ConsNoDst, h.ConsNo),
			"proCode":   h.ProNo, "sceneType": h.ElecType,
			"consNo": h.ConsNo, "orgNo": h.OrgNo,
		}},
	}
	biz, err := c.nativeCall("/emss-bia-balance-front/member/c16/f01",
		map[string]any{"serviceCode": "0101143", "source": "app", "target": h.ProNo, "data": data})
	if err != nil {
		return nil, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, err
	}
	if list := findList(biz, "list"); len(list) > 0 {
		if m, ok := list[0].(map[string]any); ok {
			return m, nil
		}
	}
	return nil, fmt.Errorf("余额查询没有返回数据")
}

// Daily queries c11/f01 daily usage (valley/flat/peak/tip) and month-to-date totalPq.
func (c *Client) Daily(h Household, consType, start, end string) ([]DailyUsage, float64, error) {
	src := FirstNonEmpty(h.ConsNoDst, h.ConsNo)
	data := map[string]any{
		"acctId": "acctid01", "channelCode": "SGAPP",
		"consNo": src, "consNosrc": src,
		"startTime": start, "endTime": end, "consType": consType,
		"funcCode": "ALIPAY_01", "orgNo": h.OrgNo, "proCode": h.ProNo,
		"promotCode": "1", "promotType": "1", "serialNo": "", "srvCode": "",
		"userName": "acctid01",
	}
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c11/f01",
		map[string]any{"serviceCode": "BCP_000026", "source": "app", "target": h.ProNo, "data": data})
	if err != nil {
		return nil, 0, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, 0, err
	}
	return parseDaily(biz), Num(biz["totalPq"]), nil
}

func parseDaily(biz map[string]any) []DailyUsage {
	var out []DailyUsage
	for _, item := range findList(biz, "sevenEleList") {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		day := Str(m["day"])
		if len(day) == 8 {
			day = day[:4] + "-" + day[4:6] + "-" + day[6:]
		}
		if len(day) > 10 {
			day = day[:10]
		}
		if day == "" {
			continue
		}
		d := DailyUsage{
			Date: day, Total: Num(m["dayElePq"]),
			Valley: Num(m["thisVPq"]), Flat: Num(m["thisNPq"]),
			Peak: Num(m["thisPPq"]), Tip: Num(m["thisTPq"]),
		}
		if d.Total == 0 {
			d.Total = d.Valley + d.Flat + d.Peak + d.Tip
		}
		out = append(out, d)
	}
	return out
}

// Monthly queries c51/f04 settled monthly bills for one calendar year.
func (c *Client) Monthly(h Household, year int) ([]Monthly, error) {
	src := FirstNonEmpty(h.ConsNoDst, h.ConsNo)
	data := map[string]any{
		"year": year, "consNo": src, "provinceCode": h.ProNo,
		"startYm": fmt.Sprintf("%d01", year), "endYm": fmt.Sprintf("%d12", year),
		"funcCode": "ALIPAY_01",
	}
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c51/f04",
		map[string]any{"serviceCode": "BCP_000026", "source": "app", "target": h.ProNo, "data": data})
	if err != nil {
		return nil, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, err
	}
	return parseMonthly(biz), nil
}

func parseMonthly(biz map[string]any) []Monthly {
	list := findList(biz, "list")
	if list == nil {
		list = findList(biz, "mothEleList")
	}
	var out []Monthly
	for _, item := range list {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		ym := strings.ReplaceAll(FirstNonEmpty(Str(m["ym"]), Str(m["month"])), "-", "")
		if len(ym) != 6 {
			continue
		}
		pq := Num(m["monthPq"])
		if pq == 0 {
			pq = Num(m["monthEleNum"])
		}
		fee := Num(m["monthAmt"])
		if fee == 0 {
			fee = Num(m["monthEleCost"])
		}
		if pq == 0 || fee == 0 {
			var subPq, subFee float64
			for _, sub := range findList(m, "eleList") {
				if sm, ok := sub.(map[string]any); ok {
					subPq += Num(sm["pq"])
					subFee += Num(sm["amt"])
				}
			}
			if pq == 0 {
				pq = subPq
			}
			if fee == 0 {
				fee = subFee
			}
		}
		if pq == 0 && fee == 0 {
			continue
		}
		out = append(out, Monthly{YM: ym, Fee: fee, Pq: pq})
	}
	return out
}

// Arrearage returns the payable amount (totalAmt) if any.
func (c *Client) Arrearage(h Household) (float64, error) {
	data := c.biaData(h)
	data["serialNo"] = c.AssocID()
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c20/f01",
		map[string]any{"serviceCode": "0101294", "source": "SGAAP", "target": h.ProNo, "data": data})
	if err != nil {
		return 0, err
	}
	if v := Num(biz["totalAmt"]); v != 0 {
		return v, nil
	}
	var sum float64
	for _, item := range findList(biz, "amtList") {
		if m, ok := item.(map[string]any); ok {
			sum += Num(m["amt"])
		}
	}
	return sum, nil
}

func (c *Client) biaData(h Household) map[string]any {
	return map[string]any{
		"srvCode": "", "channelCode": "", "proCode": h.ProNo,
		"funcCode": "A10000000", "acctId": c.acc.UserID,
		"userName":   FirstNonEmpty(c.acc.Phone, h.ConsName),
		"promotType": "", "promotCode": "",
		"consNo": h.ConsNo, "consNoSrc": FirstNonEmpty(h.ConsNoDst, h.ConsNo),
		"orgNo": h.OrgNo,
	}
}

// PowerCuts queries household-level planned/fault power outage notices (c8/f04).
func (c *Client) PowerCuts(households []Household) (map[string][]PowerCut, error) {
	if len(households) == 0 {
		return map[string][]PowerCut{}, nil
	}
	listInput := make([]any, 0, len(households))
	for _, h := range households {
		listInput = append(listInput, map[string]any{
			"consNo":    h.ConsNo,
			"orgNo":     h.OrgNo,
			"targetNo":  h.ProNo,
			"startTime": "",
		})
	}
	biz, err := c.nativeCall("/emss-pfa-homepage-front/member/c8/f04", map[string]any{
		"serviceCode": "01",
		"source":      "app",
		"target":      households[0].ProNo,
		"data": map[string]any{
			"userAccountId":   c.acc.UserID,
			"consNoListInput": listInput,
		},
	})
	if err != nil {
		return nil, err
	}
	return parsePowerCuts(biz), nil
}

func parsePowerCuts(biz map[string]any) map[string][]PowerCut {
	out := map[string][]PowerCut{}
	for _, item := range findList(biz, "consNoListInput") {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		consNo := strings.TrimSpace(Str(m["consNo"]))
		if consNo == "" {
			continue
		}
		var cuts []PowerCut
		for _, rawCut := range findList(m, "powerCutList") {
			cm, _ := rawCut.(map[string]any)
			if cm == nil {
				continue
			}
			cut := PowerCut{
				ID:        strings.TrimSpace(Str(cm["poweroffId"])),
				Type:      normalizePowerCutType(Str(cm["powerType"])),
				StartTime: strings.TrimSpace(Str(cm["startTime"])),
				StopTime:  strings.TrimSpace(Str(cm["stopTime"])),
				Range:     strings.TrimSpace(Str(cm["powerRange"])),
				Area:      strings.TrimSpace(Str(cm["powerArea"])),
				Cause:     strings.TrimSpace(Str(cm["powerCause"])),
				Circuit:   strings.TrimSpace(Str(cm["powerCircuit"])),
			}
			if cut.Type == "" && cut.StartTime == "" && cut.StopTime == "" && cut.Range == "" {
				continue
			}
			cuts = append(cuts, cut)
		}
		if len(cuts) > 0 {
			out[consNo] = cuts
		}
	}
	return out
}

func normalizePowerCutType(raw string) string {
	s := strings.TrimSpace(raw)
	switch s {
	case "计划停电":
		return "计划检修"
	case "故障停电":
		return "故障抢修"
	case "临时日前停电", "临时停电":
		return "临时检修"
	default:
		return s
	}
}

// PaymentRecords queries up to 12 months of recharge/payment records for one household (c12/f01).
func (c *Client) PaymentRecords(h Household, page int) ([]PaymentRecord, error) {
	if page <= 0 {
		page = 1
	}
	now := time.Now().In(Shanghai)
	endDate := now.AddDate(0, 0, 1).Format("2006-01-02")
	bgnDate := now.AddDate(-1, 0, 3).Format("2006-01-02")
	data := c.biaData(h)
	data["serialNo"] = ""
	data["number"] = "20"
	data["page"] = page
	data["bgnPayDate"] = bgnDate
	data["endPayDate"] = endDate
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c12/f01", map[string]any{
		"serviceCode": "0101051",
		"source":      "SGAAP",
		"target":      h.ProNo,
		"data":        data,
	})
	if err != nil {
		return nil, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, err
	}
	return parsePaymentRecords(biz), nil
}

func parsePaymentRecords(biz map[string]any) []PaymentRecord {
	var out []PaymentRecord
	for _, item := range findList(biz, "payList") {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		payDate := strings.TrimSpace(Str(m["payDate"]))
		amt := Num(m["rcvAmt"])
		if payDate == "" && amt == 0 {
			continue
		}
		rec := PaymentRecord{
			PayDate:  payDate,
			Amount:   amt,
			Mode:     FirstNonEmpty(strings.TrimSpace(Str(m["remark"])), strings.TrimSpace(Str(m["payModeName"]))),
			TypeName: strings.TrimSpace(Str(m["typeName"])),
			Penalty:  Num(m["penalty"]),
			RepAmt:   Num(m["totalRepAmt"]),
			DedAmt:   Num(m["totalDedAmt"]),
			MeterAmt: Num(m["meterAmt"]),
		}
		out = append(out, rec)
	}
	return out
}
