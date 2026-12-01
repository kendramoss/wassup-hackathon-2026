package confidential

import (
	"context"
	"strings"
	"testing"
)

func TestPrivacyCoreOwnedTokensDoNotBecomeKnownOriginals(t *testing.T) {
	for _, tc := range []struct {
		class Class
		value string
	}{{ClassCompany, "Company"}, {ClassPerson, "Person"}, {ClassPlantID, "Plant"}, {ClassPlantName, "Site"}, {ClassGroup, "Group"}} {
		t.Run(tc.value, func(t *testing.T) {
			vocab := NewVocab()
			token, err := vocab.Token(tc.class, tc.value)
			if err != nil {
				t.Fatal(err)
			}
			view := vocab.Freeze()
			escape := func(s string) string {
				return strings.ReplaceAll(strings.ReplaceAll(s, "[", string(rune(92))+"u005b"), "]", string(rune(92))+"u005d")
			}
			for _, text := range []string{token, escape(token), "prefix " + token + " suffix"} {
				if hits := view.FindKnown(text); len(hits) != 0 {
					t.Errorf("owned token was mistaken for an original: %v", hits)
				}
			}
			for _, text := range []string{token + " " + tc.value, tc.value + " " + token} {
				if hits := view.FindKnown(text); len(hits) != 1 {
					t.Errorf("raw original outside owned token was not detected once: %v", hits)
				}
			}
			foreign := NewVocab()
			other, err := foreign.Token(tc.class, tc.value)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{other, escape(other), strings.Replace(token, "]", "!]", 1)} {
				if len(view.FindKnown(text)) == 0 {
					t.Error("foreign or malformed token hid a known original")
				}
			}
			if view.CheckTokens(other) != ErrUnknownToken {
				t.Error("foreign token was admitted")
			}
		})
	}
}

func TestPrivacyCoreEncodedTokensUseTheSameOwnershipBoundary(t *testing.T) {
	vocab := NewVocab()
	token, err := vocab.Token(ClassCompany, "Company")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := NewVocab().Token(ClassCompany, "Company")
	if err != nil {
		t.Fatal(err)
	}
	escape := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "[", string(rune(92))+"u005b"), "]", string(rune(92))+"u005d")
	}
	view := vocab.Freeze()
	if err := view.CheckTokens(escape(token)); err != nil {
		t.Fatal("encoded owned token refused")
	}
	if err := view.CheckTokens(escape(foreign)); err != ErrUnknownToken {
		t.Error("encoded foreign token escaped ownership validation")
	}
	if hits := view.FindKnown(escape(token) + " " + string(rune(92)) + "u0043ompany"); len(hits) != 1 {
		t.Errorf("encoded raw value outside owned token was hidden: %v", hits)
	}
}

func TestPrivacyCoreOwnedTokenCannotHideCrossBoundaryOriginal(t *testing.T) {
	vocab := NewVocab()
	token, err := vocab.Token(ClassPerson, "Person")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = vocab.Token(ClassCompany, "prefix [PERSON"); err != nil {
		t.Fatal(err)
	}
	hits := vocab.Freeze().FindKnown("prefix " + token)
	if len(hits) != 1 || hits[0].Start != 0 {
		t.Fatalf("cross-boundary original was hidden: %v", hits)
	}
}

func TestPrivacyCoreTechnicalRecognitionRequiresADomainHead(t *testing.T) {
	for _, text := range []string{"Universal", "Automated", "Masked", "Primary"} {
		if technicalDescriptor(text) {
			t.Errorf("modifier alone became a technical exemption: %s", text)
		}
	}
	for _, text := range []string{"Primary Input Components", "Key Specifications", "Universal Asynchronous", "Automated Optical Inspection"} {
		if !technicalDescriptor(text) {
			t.Errorf("ordinary technical phrase unrecognized: %s", text)
		}
	}
}

func TestPrivacyCoreTechnicalMeaningSurvivesUnlabelledNarrative(t *testing.T) {
	texts := []string{
		"The motherboard production includes masked-SLA, soldering and Automated Optical Inspection in China.",
		"The micro-USB input port is soldered to a printed circuit board in Malaysia.",
		"The ratchet handle, sockets and extensions establish the assembly's function.",
		"The Universal Asynchronous Receiver Transmitter communicates over the serial interface.",
		"A daughterboard connector and semiconductor wafer undergo photolithography and plasma etching.",
		"The gearbox housing, camshaft bearing and hydraulic actuator are machined before anodizing.",
		"An optical transceiver and surface mount capacitor undergo automated inspection.",
		"EARLIER CBP RULINGS\nNY N123456\nCBP HOLDING: the ratchet handle is produced in Vietnam.",
	}
	for _, text := range texts {
		t.Run(text, func(t *testing.T) {
			out, _ := fix4Output(t, text, nil)
			if out != text {
				t.Errorf("technical/public meaning changed:\ninput %s\noutput %s", text, out)
			}
		})
	}
}

func TestPrivacyCoreTechnicalWordsDoNotExemptPrivateParties(t *testing.T) {
	names := []string{"motherboard", "motherboard production", "Automated Optical Inspection", "micro-USB input port", "ratchet handle", "Universal Asynchronous", "CBP HOLDING", "EARLIER CBP RULINGS", "Cotton Fabric"}
	for _, name := range names {
		for _, role := range []string{"Supplier", "Contact", "Company", "Person"} {
			t.Run(role+"/"+name, func(t *testing.T) {
				text := role + ": " + name + "\nOrigin: Vietnam\nHTS 8517.62\nUSD 100"
				out, _ := fix4Output(t, text, nil)
				if strings.Contains(out, name) {
					t.Errorf("explicit party escaped through descriptor recognition: %s", out)
				}
				if !strings.Contains(out, "Vietnam") || !strings.Contains(out, "8517.62") || !strings.Contains(out, "USD 100") {
					t.Error("neighbouring legal facts changed")
				}
			})
		}
	}
	for _, text := range []string{"Automated Optical Inspection LLC ships the goods.", "Motherboard Components Ltd. made the shipment.", "Ratchet Handle GmbH produced the sample."} {
		out, _ := fix4Output(t, text, nil)
		if out == text {
			t.Errorf("technical-named real company escaped: %s", out)
		}
	}
	for _, name := range names {
		inv := NewInventory()
		inv.Add(ClassCompany, name)
		detected, err := NewDetector(NewNER()).Detect(context.Background(), "Use "+name+" for this order.", inv)
		if err != nil {
			t.Fatal(err)
		}
		if len(detected.Spans) == 0 {
			t.Errorf("known private inventory lost priority: %s", name)
		}
	}
}
