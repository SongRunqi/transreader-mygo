package main

import "time"

// The demo plays a recorded reply through the same parser and the same views a
// real translation goes through, so the streaming can be watched without the
// network: `curl -X POST http://127.0.0.1:15487/api/demo`.
const demoReply = `[
{"en":"The study shows that attention mechanisms, which were first proposed for translation, have become essential for most NLP tasks.","zh":"该研究表明，注意力机制——最初为翻译任务提出——已成为大多数自然语言处理任务的关键。","structure":"主谓宾（宾语从句内嵌非限制性定语从句）","tense":"一般现在时 / 现在完成时",
 "analysis":{"chunks":[
   {"role":"主语","en":"The study","zh":"该研究"},
   {"role":"谓语","en":"shows","zh":"表明"},
   {"role":"宾语从句","children":[
     {"role":"引导词","en":"that","zh":"（引导词）"},
     {"role":"主语","en":"attention mechanisms","zh":"注意力机制"},
     {"role":"定语从句","children":[
       {"role":"引导词","en":"which","zh":"（关系代词）"},
       {"role":"谓语","en":"were first proposed","zh":"最初被提出"},
       {"role":"目的状语","en":"for translation","zh":"为翻译"}
     ]},
     {"role":"谓语","en":"have become","zh":"已成为"},
     {"role":"表语","en":"essential","zh":"关键的"},
     {"role":"状语","en":"for most NLP tasks","zh":"对于大多数 NLP 任务"}
   ]}
 ]},
 "tip":"that 引导宾语从句作 shows 的宾语；从句内 which 引导非限制性定语从句修饰 attention mechanisms，用逗号与主句隔开。"},
{"en":"The encoder processes the input, while the decoder generates the output.","zh":"编码器处理输入，而解码器生成输出。","structure":"并列句（while 引导对比分句）","tense":"一般现在时",
 "analysis":{"chunks":[
   {"role":"主语","en":"The encoder","zh":"编码器"},
   {"role":"谓语","en":"processes","zh":"处理"},
   {"role":"宾语","en":"the input","zh":"输入"},
   {"role":"连词","en":", while","zh":"而"},
   {"role":"并列分句","children":[
     {"role":"主语","en":"the decoder","zh":"解码器"},
     {"role":"谓语","en":"generates","zh":"生成"},
     {"role":"宾语","en":"the output","zh":"输出"}
   ]},
   {"role":"标点","en":".","zh":"。"}
 ]},
 "tip":"while 在此表对比（“而”），连接两个地位对等的并列分句，不是时间状语从句。"}
]`

// demoStream feeds the recorded reply to the parser a few bytes at a time, at
// the pace of a model answering, and reports what it makes of it.
func (a *app) demoStream(text string, onUpdate func(StreamUpdate)) {
	a.mu.Lock()
	stop := a.demoStop
	a.mu.Unlock()

	p := &streamParser{sources: splitSourceSentences(text)}
	const piece = 9
	for i := 0; i < len(demoReply); i += piece {
		end := i + piece
		if end > len(demoReply) {
			end = len(demoReply)
		}
		p.feed(demoReply[i:end], onUpdate)
		select {
		case <-stop:
			return
		case <-time.After(13 * time.Millisecond):
		}
	}
}

// startDemo shows the streaming a real translation goes through, without
// asking a provider. Pressing the button again replays it from the start.
func (a *app) startDemo() {
	a.mu.Lock()
	if a.demoStop != nil {
		close(a.demoStop) // stop the replay that may still run
	}
	a.demoStop = make(chan struct{})
	// The demo does not pile up: the last one goes.
	kept := make([]*item, 0, len(a.items))
	for _, it := range a.items {
		if it.Source != "demo" {
			kept = append(kept, it)
		}
	}
	a.items = kept
	a.mu.Unlock()

	a.enqueue("The study shows that attention mechanisms, while the decoder generates the output.", "demo")
	a.focusWindow()
}
