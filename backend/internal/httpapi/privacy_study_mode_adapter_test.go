package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"time"
)

type studyModeReceipt struct {
	Policy       string `json:"policy"`
	Changed      bool   `json:"changed"`
	RemovedLines int    `json:"removed_lines"`
	InputSHA     string `json:"input_sha256"`
	OutputSHA    string `json:"output_sha256"`
}

func studyModeFacts(mode, text string) (string, studyModeReceipt, error) {
	receipt := studyModeReceipt{Policy: "closed_nondecision_values_v1"}
	if len(text) > 8<<20 {
		return "", receipt, errStudyWorkflow
	}
	driver, err := filepath.Abs("../../../eval/privacy/study_driver.py")
	if err != nil {
		return "", receipt, errStudyWorkflow
	}
	input, _ := json.Marshal(map[string]string{"mode": mode, "text": text})
	script := `import importlib.util,json,sys
s=importlib.util.spec_from_file_location('privacy_study_mode',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
x=json.load(sys.stdin);out=m.mode_input(x['mode'],x['text'])
print(json.dumps({'text':out,'changed':out!=x['text'],'removed_lines':len(x['text'].splitlines())-len(out.splitlines())}))`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "python3", "-I", "-B", "-c", script, driver)
	command.Stdin = bytes.NewReader(input)
	output, err := command.Output()
	if err != nil || len(output) > 64<<20 {
		return "", receipt, errStudyWorkflow
	}
	var result struct {
		Text         string `json:"text"`
		Changed      bool   `json:"changed"`
		RemovedLines int    `json:"removed_lines"`
	}
	if json.Unmarshal(output, &result) != nil || result.RemovedLines < 0 {
		return "", receipt, errStudyWorkflow
	}
	before, after := sha256.Sum256([]byte(text)), sha256.Sum256([]byte(result.Text))
	receipt.Changed = result.Changed
	receipt.RemovedLines = result.RemovedLines
	receipt.InputSHA = hex.EncodeToString(before[:])
	receipt.OutputSHA = hex.EncodeToString(after[:])
	return result.Text, receipt, nil
}
