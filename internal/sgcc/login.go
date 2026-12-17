package sgcc

// Native app channel login (csc-service):
//   c1/f01 -> request SMS code, returns codeKey + businessType
//   c2/f02 -> exchange code for the hosted token

// SendSMSCode requests a login SMS code. Returns codeKey and the businessType
// that worked (LoginSMS must reuse it).
func (c *Client) SendSMSCode(phone string) (string, string, error) {
	var lastErr error
	for _, bt := range []string{"login", "thirdbind"} {
		resp, err := c.nativeAPI("/emss-uia-center-front/member/c1/f01", map[string]any{
			"token": "",
			"quInfo": map[string]any{
				"account": phone, "businessType": bt, "sendType": "0",
			},
			"uscInfo": nativeUSC(c.AssocID(), "127.0.0.1"),
		}, false)
		if err != nil {
			return "", "", err
		}
		rc, msg, biz := nativeBiz(resp)
		if biz != nil && Str(biz["codeKey"]) != "" {
			return Str(biz["codeKey"]), bt, nil
		}
		if msg == "" {
			msg = Str(resp["message"])
		}
		lastErr = friendlyBizError(rc, msg)
		if rc != "0200" {
			break
		}
	}
	return "", "", lastErr
}

// LoginSMS exchanges the SMS code for a hosted token and userID.
func (c *Client) LoginSMS(phone, code, codeKey, businessType string) (string, string, error) {
	if businessType == "" {
		businessType = "login"
	}
	resp, err := c.nativeAPI("/emss-uia-center-front/member/c2/f02", map[string]any{
		"token": "",
		"quInfo": map[string]any{
			"account": phone, "code": code, "codeKey": codeKey,
			"businessType": businessType, "isAgree": "1",
			"optSys": "android", "pushId": c.AssocID(),
		},
		"uscInfo": nativeUSC(c.AssocID(), "127.0.0.1"),
	}, true)
	if err != nil {
		return "", "", err
	}
	rc, msg, biz := nativeBiz(resp)
	token := ""
	if biz != nil {
		token = Str(biz["token"])
	}
	if token == "" {
		if msg == "" {
			msg = Str(resp["message"])
		}
		return "", "", friendlyBizError(rc, msg)
	}
	userID := ""
	if biz != nil {
		if ui, ok := biz["userInfo"].(map[string]any); ok {
			userID = FirstNonEmpty(Str(ui["userId"]), Str(ui["userID"]))
		}
	}
	return token, userID, nil
}
