import test from "node:test";
import assert from "node:assert/strict";
import {eventPresentation} from "./static/output.mjs";
import {createState,applyEvent,displayEvents} from "./static/state.mjs";
for (const source of ["codex", "claude"]) {
 test(`${source} uses canonical message, command, tool and error payloads`, () => {
 const present=(type,payload)=>eventPresentation({source,type,payload});
 assert.equal(present("message.completed",{item:{id:"m",text:"hello"}}).text,"hello");
 assert.match(present("command.completed",{item:{id:"c",command:"go test",output:"ok",exit_code:0}}).text,/ok/);
 const tool=present("tool.completed",{item:{id:"t",name:"Read",input:{path:"a.go"},output:"file contents",is_error:false}});
 assert.match(tool.text,/Read/); assert.match(tool.text,/file contents/);
 assert.equal(present("error",{message:"closed"}).kind,"error");
 assert.equal(present("turn.failed",{message:"unavailable"}).text,"unavailable");
 });
}
test("tool result retains call identity and input across phases for either source",()=>{
 for(const source of ["codex","claude"]){
  const state=createState();
  const base={source,session_id:"s",temporal_execution_id:"e",generation:1};
  applyEvent(state,{...base,id:"call",cursor:"1",source_sequence:1,type:"tool.started",payload:{item:{id:"tool",name:"Read",input:{file_path:"a.go"},status:"in_progress",is_error:false}}});
  applyEvent(state,{...base,id:"result",cursor:"2",source_sequence:2,type:"tool.completed",payload:{item:{id:"tool",output:"contents",status:"completed",is_error:false}}});
  const output=displayEvents(state);assert.equal(output.length,1);
  const text=eventPresentation(output[0]).text;assert.match(text,/Read/);assert.match(text,/a.go/);assert.match(text,/contents/);
  applyEvent(state,{...base,id:"call",cursor:"3",generation:2,source_sequence:1,type:"tool.started",payload:{item:{id:"tool",name:"Read",input:{file_path:"a.go"},status:"in_progress",is_error:false}}});
  const replaced=displayEvents(state);assert.equal(replaced[0].type,"tool.completed");
  assert.match(eventPresentation(replaced[0]).text,/Read/);assert.match(eventPresentation(replaced[0]).text,/a.go/);
 }
});
test("out-of-order tool phases preserve the newest result and earlier call metadata",()=>{
 const state=createState(),base={source:"claude",session_id:"s",temporal_execution_id:"e",generation:1};
 applyEvent(state,{...base,id:"result",cursor:"1",source_sequence:2,type:"tool.completed",payload:{item:{id:"tool",output:"denied",is_error:true,status:"failed"}}});
 applyEvent(state,{...base,id:"call",cursor:"2",source_sequence:1,type:"tool.started",payload:{item:{id:"tool",name:"Read",input:{file_path:"a.go"},is_error:false,status:"in_progress"}}});
 const [event]=displayEvents(state);assert.equal(event.type,"tool.completed");assert.equal(event.payload.item.status,"failed");assert.equal(event.payload.item.is_error,true);
 assert.match(eventPresentation(event).text,/Read/);assert.match(eventPresentation(event).text,/denied/);
});
