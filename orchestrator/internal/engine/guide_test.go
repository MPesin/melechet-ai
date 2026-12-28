package engine

import (
	"strings"
	"testing"
)

// Every topic offered to agents has a file, and every file is offered.
func TestGuideTopicsMatchFiles(t *testing.T) {
	entries, err := guideFiles.ReadDir("guide")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, e := range entries {
		files[strings.TrimSuffix(e.Name(), ".md")] = true
	}
	for _, topic := range guideTopics {
		if !files[topic.name] {
			t.Errorf("topic %q has no file guide/%s.md", topic.name, topic.name)
		}
		delete(files, topic.name)
		if body := guideText(topic.name); !strings.HasPrefix(body, "# ") {
			t.Errorf("topic %q does not start with a title: %.40q", topic.name, body)
		}
	}
	for name := range files {
		t.Errorf("guide/%s.md is not listed in guideTopics", name)
	}
}

func TestGuideUnknownTopicListsTopics(t *testing.T) {
	got := guideText(" Billing ")
	for _, topic := range guideTopics {
		if !strings.Contains(got, "- "+topic.name+":") {
			t.Errorf("the answer for an unknown topic does not offer %q:\n%s", topic.name, got)
		}
	}
	if guideText(" Schedules ") != guideText("schedules") {
		t.Error("a topic should be found whatever its case and spacing")
	}
}

// The chat tools the guide names must exist, or it sends agents to tools they do not have.
func TestGuideNamesRealChatTools(t *testing.T) {
	known := map[string]bool{}
	for _, tool := range chatTools {
		known[tool.Name] = true
	}
	for _, name := range []string{"read_guide", "create_schedule", "update_schedule", "pause_schedule", "resume_schedule",
		"start_schedule_now", "delete_schedule", "define_agent"} {
		if !known[name] {
			t.Errorf("the guide names the chat tool %q, which does not exist", name)
		}
		if name != "read_guide" && !strings.Contains(guideText("schedules")+guideText("agents"), name) {
			t.Errorf("the guide no longer names %q; drop it from this test", name)
		}
	}
}

// A ticket agent's schedule tools run through the chat tools of the same names.
func TestWorkerScheduleToolsAreChatTools(t *testing.T) {
	known := map[string]bool{}
	for _, tool := range chatTools {
		known[tool.Name] = true
	}
	for name := range workerScheduleTools {
		if !known[name] {
			t.Errorf("worker tool %q has no chat tool behind it", name)
		}
	}
	for _, name := range []string{"resume_schedule", "delete_schedule"} {
		if workerScheduleTools[name] {
			t.Errorf("%s is the customer's decision and must not be open to a ticket agent", name)
		}
	}
}
