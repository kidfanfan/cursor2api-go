package main

import (
	"cursor2api-go/models"
	"cursor2api-go/utils"
	"fmt"
	"strings"
)

func main() {
	triggerSignal := "<<CALL_fe9dd117>>"

	// 模拟一个简单的 tool call（这种能成功）
	simpleCall := triggerSignal + "\n" +
		`<invoke name="exec">{"command": "ls -la /home/goku/"}</invoke>`

	// 模拟一个复杂的 heredoc tool call（这种会失败）
	heredocCall := triggerSignal + "\n" +
		`<invoke name="exec">{"command": "cat > /tmp/write_reflection.py << 'ENDOFSCRIPT'\ncontent = \"\"\"反思记录\n\n一、两份评审核心共识\n\nmario（编辑）和 link（读者）均高度认可\n\"\"\"\n\nwith open('/tmp/test.txt', 'w') as f:\n    f.write(content)\nprint('done')\nENDOFSCRIPT\npython3 /tmp/write_reflection.py"}</invoke>`

	// 模拟一个参数中包含 </invoke> 的情况
	nestedInvokeCall := triggerSignal + "\n" +
		`<invoke name="exec">{"command": "echo '</invoke>' > /tmp/test.txt"}</invoke>`

	fmt.Println("=== 测试 1: 简单 tool call ===")
	testParse(simpleCall, triggerSignal)

	fmt.Println("\n=== 测试 2: heredoc tool call ===")
	testParse(heredocCall, triggerSignal)

	fmt.Println("\n=== 测试 3: 参数中包含 </invoke> ===")
	testParse(nestedInvokeCall, triggerSignal)

	// 测试流式场景
	fmt.Println("\n=== 测试 4: 流式 heredoc (逐字符) ===")
	testStreamParse(heredocCall, triggerSignal)

	// 测试实际的 session-file 3 line 28 的内容模式
	fmt.Println("\n=== 测试 5: 模拟出现 </invoke> 子串的 XML 参数 ===")
	// 如果模型的输出在 JSON 参数中包含 `</invoke>` 字符串，
	// 那么 tryParseToolCall 的 strings.Index(p.pending, invokeEndTag) 
	// 会找到**参数内部**的那个 `</invoke>` 而不是真正的结束标签！
	trickyCall := triggerSignal + "\n" +
		`<invoke name="exec">{"command": "echo '<invoke name=\"test\">foo</invoke>' > /tmp/test.txt"}</invoke>`
	testParse(trickyCall, triggerSignal)
}

func testParse(input, triggerSignal string) {
	parser := utils.NewCursorProtocolParser(models.CursorParseConfig{
		TriggerSignal:   triggerSignal,
		ThinkingEnabled: false,
	})

	events := parser.Feed(input)
	events = append(events, parser.Finish()...)

	fmt.Printf("  输入长度: %d\n", len(input))
	fmt.Printf("  事件数量: %d\n", len(events))
	for i, e := range events {
		switch e.Kind {
		case models.AssistantEventText:
			content := e.Text
			if len(content) > 100 {
				content = content[:100] + "..."
			}
			fmt.Printf("  事件[%d]: TEXT -> %q\n", i, content)
		case models.AssistantEventToolCall:
			if e.ToolCall != nil {
				args := e.ToolCall.Function.Arguments
				if len(args) > 100 {
					args = args[:100] + "..."
				}
				fmt.Printf("  事件[%d]: TOOL_CALL -> name=%s, args=%q\n", i, e.ToolCall.Function.Name, args)
			}
		case models.AssistantEventThinking:
			fmt.Printf("  事件[%d]: THINKING\n", i)
		}
	}
}

func testStreamParse(input, triggerSignal string) {
	parser := utils.NewCursorProtocolParser(models.CursorParseConfig{
		TriggerSignal:   triggerSignal,
		ThinkingEnabled: false,
	})

	// 模拟逐块流式输入（每次 50 字符）
	var allEvents []models.AssistantEvent
	chunkSize := 50
	for i := 0; i < len(input); i += chunkSize {
		end := i + chunkSize
		if end > len(input) {
			end = len(input)
		}
		chunk := input[i:end]
		events := parser.Feed(chunk)
		allEvents = append(allEvents, events...)
	}
	allEvents = append(allEvents, parser.Finish()...)

	fmt.Printf("  总事件数: %d\n", len(allEvents))
	toolCallCount := 0
	textCount := 0
	for _, e := range allEvents {
		if e.Kind == models.AssistantEventToolCall {
			toolCallCount++
		} else if e.Kind == models.AssistantEventText {
			textCount++
		}
	}
	fmt.Printf("  ToolCall 事件: %d, Text 事件: %d\n", toolCallCount, textCount)

	// 检查是否有 tool call 被错误地作为 text 输出
	for i, e := range allEvents {
		if e.Kind == models.AssistantEventText && strings.Contains(e.Text, triggerSignal) {
			fmt.Printf("  ⚠️ 事件[%d]: triggerSignal 泄漏到 TEXT 事件中!\n", i)
		}
	}
}
