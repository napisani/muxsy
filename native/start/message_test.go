package start

import (
	"encoding/json"
	"testing"
)

func TestOnlyAMessageWithTheLaunchsTokenIsTaken(t *testing.T) {
	message, err := Parse(`muxsy:{"type":"badge","count":3,"token":"secret"}`, "secret")
	if err != nil || message.Type != Badge || message.Count != 3 {
		t.Fatalf("the page's: %+v, %v", message, err)
	}
	for _, forged := range []string{
		`muxsy:{"type":"badge","count":3}`,
		`muxsy:{"type":"badge","count":3,"token":""}`,
		`muxsy:{"type":"badge","count":3,"token":"other"}`,
		`{"type":"badge","count":3,"token":"secret"}`,
		`muxsy:not json`,
		``,
	} {
		if message, err := Parse(forged, "secret"); err == nil {
			t.Errorf("%q was taken as %+v", forged, message)
		}
	}
}

func TestAPageGoesHomeForAReasonTheStartPageKnows(t *testing.T) {
	for reason, want := range map[string]string{"": Choose, Unpaired: Unpaired, Revoked: Revoked, "failed": Choose, `");alert(1)//`: Choose} {
		text, err := json.Marshal(Message{Type: Home, Reason: reason, Token: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		if message, err := Parse("muxsy:"+string(text), "secret"); err != nil || message.Reason != want {
			t.Errorf("%q: %+v, %v", reason, message, err)
		}
	}
}

func TestOnlyAWebAddressIsOpenedOutside(t *testing.T) {
	for address, want := range map[string]bool{
		"https://github.com/a/b/pull/1": true,
		"http://localhost:3000/":        true,
		"file:///etc/passwd":            false,
		"javascript:alert(1)":           false,
		"vscode://file/x":               false,
		"":                              false,
	} {
		_, err := Parse(`muxsy:{"type":"open","url":"`+address+`","token":"secret"}`, "secret")
		if (err == nil) != want {
			t.Errorf("%q: %v", address, err)
		}
	}
}
