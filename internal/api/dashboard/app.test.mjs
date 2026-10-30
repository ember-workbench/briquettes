import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import { Element } from "./dom-test-helper.mjs";

test("dashboard selects the newest paged execution, handles empty repositories, and submits the selected named workflow", async t=>{
  const html=await readFile(new URL("./static/index.html",import.meta.url),"utf8");
  const frames=new Map(),streams=[],observers=[];let nextFrame=0;
  const flushFrames=(time=performance.now())=>{const pending=[...frames.values()];frames.clear();for(const fn of pending)fn(time);};
  const settle=async()=>{for(let i=0;i<12;i++){await new Promise(resolve=>setImmediate(resolve));flushFrames();}};
  const nodes=new Map([...html.matchAll(/\bid="([^"]+)"/g)].map(match=>[match[1],new Element()]));
  for (const id of ["dashboard-content", "refresh-feedback"]) {
    const properties = new Map();
    nodes.get(id).style = { setProperty: (key, value) => properties.set(key, value), getPropertyValue: key => properties.get(key) };
  }
  nodes.get("repository").tagName="SELECT";nodes.get("workflow-select").tagName="SELECT";
  const document={documentElement:{style:{setProperty(){}}},hidden:false,getElementById:id=>{assert(nodes.has(id),`missing DOM element ${id}`);return nodes.get(id);},querySelector:selector=>nodes.get(selector.slice(1)),createElement:tag=>new Element(tag),createDocumentFragment:()=>new Element("fragment"),createTextNode:text=>({textContent:text}),addEventListener(){}};
  const listeners={},location={href:"http://localhost/",pathname:"/"};
  const history={pushState(_state,_title,path){location.pathname=path;location.href="http://localhost"+path;},replaceState(...args){this.pushState(...args);}};
  let submitted, outputDelay;const pages=[], savedEvents=[], outputRequests=[];let requests=0;
  const fetch=async(path,options={})=>{
    requests++;
    const url=new URL(path,"http://localhost");let body;
    if(url.pathname==="/api/repositories")body={items:[{id:"homelab",url:"https://github.com/example/homelab.git",base_branch:"main",workflows:["maintenance"]},{id:"empty",url:"https://github.com/example/empty.git",base_branch:"main",workflows:["maintenance"]}],next_cursor:""};
    else if(url.pathname.endsWith("/workflows"))body={items:[{id:"maintenance",template:"software-change",description:"Choose for <script>changes</script>\n第二行",inputs:{task_title:{type:"string",required:true},task_description:{type:"string",required:false},working_branch:{type:"git_branch",required:true},custom_context:{type:"string",required:false,default:"example",description:"<img src=x onerror=alert(1)>\nProvide useful context. 第二行"}}}]};
    else if(url.pathname==="/api/executions"&&options.method==="POST"){submitted=JSON.parse(options.body);body={execution_id:submitted.execution_id,status_url:"/api/executions/"+submitted.execution_id};}
    else if(url.pathname==="/api/executions"){
      const cursor=url.searchParams.get("cursor");pages.push(cursor);assert.ok(["homelab","empty"].includes(url.searchParams.get("repository")),"listing uses configured repository IDs");
      const items=url.searchParams.get("repository")==="empty"?[]:cursor==="0"?[{execution_id:"old",accepted_snapshot:{inputs:{task:"Old task"}},workflow:"maintenance",state:"completed",started_at:"2026-10-20T00:00:00Z"}]:cursor==="1"?[{execution_id:"new",accepted_snapshot:{inputs:{task_title:"New title",task_description:"Long description"}},workflow:"maintenance",state:"completed",started_at:"2026-10-23T00:00:00Z"}]:[];
      body={items,next_cursor:cursor==="0"?"1":"2"};
    } else if(url.pathname.endsWith("/events")){
      outputRequests.push(url.pathname);
      if(outputDelay?.path===url.pathname)await outputDelay.promise;
      const records=url.pathname.includes("/new/")?savedEvents:url.pathname.includes("/old/")?Array.from({length:625},(_,i)=>({id:"old-"+i,cursor:String(i+1),generation:1,execution_id:"old",source:"codex",type:"message.completed",payload:{item:{text:"Old message "+i}}})):[];
      const items=records.filter(e=>BigInt(e.cursor)>BigInt(url.searchParams.get("cursor")||0)).slice(0,Number(url.searchParams.get("limit")));
      if(url.pathname.includes("/old/")) {
        flushFrames();
        assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,0,"snapshot pages stay hidden until detail is loaded");
      }
      body={items,next_cursor:items.at(-1)?.cursor||url.searchParams.get("cursor")||"0"};
    }
    else if(url.pathname.endsWith("/detail"))body={execution:{execution_id:url.pathname.split("/")[3],workflow:"maintenance",state:"completed"},temporal_executions:[],visits:[],attempts:[],sessions:[]};
    else body={execution_id:url.pathname.split("/").at(-1),state:"completed"};
    return new Response(JSON.stringify(body),{status:200,headers:{"Content-Type":"application/json"}});
  };
  const replacements={matchMedia:()=>({matches:false}),document,location,history:history,fetch,window:{addEventListener:(name,fn)=>listeners[name]=fn},Option:class extends Element{constructor(text,value){super("option");this.textContent=text;this.value=value;}},EventSource:class{static CLOSED=2;constructor(){this.listeners={};streams.push(this);}addEventListener(name,fn){this.listeners[name]=fn;}close(){}},requestAnimationFrame:fn=>{frames.set(++nextFrame,fn);return nextFrame;},cancelAnimationFrame:id=>frames.delete(id),ResizeObserver:class{constructor(fn){this.fn=fn;this.targets=[];observers.push(this);}observe(target){this.targets.push(target);}},setInterval:()=>0};
  const previous=new Map(Object.keys(replacements).map(key=>[key,globalThis[key]]));
  Object.assign(globalThis,replacements);
  t.after(()=>{listeners.pagehide?.();for(const [key,value]of previous){if(value===undefined)delete globalThis[key];else globalThis[key]=value;}});
  await import("./static/app.mjs");await settle();
  assert.equal(location.pathname,"/repositories/homelab/executions/new");assert(pages.includes("1"));assert.equal(nodes.get("title").textContent,"New title");
  assert.deepEqual(nodes.get("executions").children.map(execution=>execution.children.find(child=>child.className==="execution-title").textContent),["New title","Old task"]);
  const feed=streams.at(-1);
  const deliver=feed.listeners.events;
  feed.listeners.events=message=>{savedEvents.push(JSON.parse(message.data));deliver(message);};
  for(let i=1;i<=100;i++)feed.listeners.events({data:JSON.stringify({id:"event-"+i,cursor:String(i),generation:1,execution_id:"new",source:"codex",type:"message.completed",payload:{item:{id:"item-"+i,text:"Message "+i}}})});
  assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,0,"burst waits for the next paint frame");
  assert.equal(frames.size,1,"one frame handles the entire burst");
  flushFrames();
  assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,100);
  const scroll=nodes.get("output-scroll");
  assert.equal(scroll.scrollTop,700,"first replay positions directly at latest");
  scroll.scrollHeight=1200;
  const emit=(id)=>feed.listeners.events({data:JSON.stringify({id:"event-"+id,cursor:String(id),generation:1,execution_id:"new",source:"codex",type:"message.completed",payload:{item:{id:"item-"+id,text:"Message "+id}}})});
  emit(101);flushFrames(0);flushFrames(0);flushFrames(100);
  assert(scroll.scrollTop>700 && scroll.scrollTop<900,"new output scrolls gradually");
  scroll.listeners.scroll();assert.equal(nodes.get("follow-state").textContent,"End of recorded output");
  nodes.get("jump-top").onclick();assert.equal(scroll.scrollTop,0);
  emit(102);flushFrames(200);assert.equal(scroll.scrollTop,0,"new output does not interrupt reading at the top");
  assert.equal(nodes.get("jump").hidden,false);
  nodes.get("jump").onclick();assert.equal(scroll.scrollTop,900);
  flushFrames(300);assert.equal(nodes.get("jump").hidden,true);
  scroll.scrollHeight=1400;emit(103);flushFrames(300);flushFrames(300);flushFrames(400);
  assert(scroll.scrollTop>900 && scroll.scrollTop<1100,"Jump to latest resumes gentle following");
  flushFrames(700);
  const observer=observers.find(o=>o.targets.includes(scroll));
  assert(observer,"follow observes the scroll viewport as well as its contents");
  assert(observer.targets.includes(nodes.get("entries")));
  scroll.clientHeight=200;observer.fn();flushFrames(700);flushFrames(1000);
  assert.equal(scroll.scrollTop,1200,"viewport shrinking keeps the latest output in view");
  nodes.get("entries").dataset.geometry=true;nodes.get("entries").parentNode=scroll;
  scroll.scrollTop=250;scroll.listeners.scroll();
  const articles=nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE");
  const eventDetails=articles[0].children[1].children.find(n=>n.tagName==="DETAILS");eventDetails.open=true;
  const beforeRequests=requests,beforeStreams=streams.length;
  nodes.get("executions").children.find(n=>n.getAttribute("aria-pressed")==="true").onclick();await settle();
  assert.equal(requests,beforeRequests);assert.equal(streams.length,beforeStreams);
  assert.equal(scroll.scrollTop,250);assert.equal(eventDetails.open,true);
  emit(104);emit(104);
  feed.listeners.events({data:JSON.stringify({id:"lifecycle",cursor:"105",generation:1,execution_id:"new",source:"codex",type:"turn.started",payload:{}})});
  flushFrames();assert.match(nodes.get("jump").textContent,/^1 new messages/);assert.equal(scroll.scrollTop,250);
  const main=nodes.get("dashboard-view"),touch=y=>({target:main,touches:[{clientX:0,clientY:y}],cancelable:true,preventDefault(){}});
  main.listeners.touchstart(touch(0));main.listeners.touchmove(touch(100));
  await main.listeners.touchend();await settle();
  assert.equal(streams.length,beforeStreams,"refresh keeps the healthy stream");
  assert.equal(scroll.scrollTop,250,"refresh preserves paused reading position");
  assert.equal(eventDetails.open,true);assert.equal(nodes.get("refresh-feedback").hidden,true);
  location.pathname="/repositories/homelab/executions/old";listeners.popstate();await settle();
  deliver({data:JSON.stringify({id:"stale",cursor:"106",generation:1,execution_id:"new",source:"codex",type:"message.completed",payload:{item:{text:"Stale"}}})});await settle();
  assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,625,"old stream cannot contaminate selection");
  location.pathname="/repositories/homelab/executions/new";listeners.popstate();await settle();
  assert.equal(scroll.scrollTop,250,"back navigation restores the paused execution");
  assert.equal(nodes.get("jump").hidden,false);assert.match(nodes.get("jump").textContent,/^1 new messages/);
  assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,104);
  scroll.scrollTop=scroll.scrollHeight-scroll.clientHeight;scroll.listeners.scroll();
  assert.equal(nodes.get("jump").hidden,true);assert.doesNotMatch(nodes.get("jump").textContent,/new messages/);
  nodes.get("repository").onchange({target:{value:"empty"}});await settle();
  assert.equal(location.pathname,"/repositories/empty/executions");assert.equal(nodes.get("empty-state").hidden,false);assert.equal(nodes.get("empty-new-execution").hidden,false);
  await nodes.get("empty-new-execution").onclick();await settle();
  assert.equal(nodes.get("execution-dialog").open,true);assert.equal(nodes.get("workflow-select").value,"maintenance");
  const fields=nodes.get("execution-inputs").querySelectorAll("[data-workflow-input]");fields.find(f=>f.name==="task_title").value="Fix it";fields.find(f=>f.name==="working_branch").value="fix/task";
  assert.equal(fields[0].name,"task_title");assert.equal(fields[0].tagName,"INPUT");
  assert.equal(fields[1].name,"task_description");assert.equal(fields[1].tagName,"TEXTAREA");assert.equal(fields[1].required,false);
  assert.equal(nodes.get("workflow-description").textContent,"Choose for <script>changes</script>\n第二行");
  assert.equal(nodes.get("workflow-description").hidden,false);
  const custom=fields.find(f=>f.name==="custom_context");
  assert.equal(custom.value,"example");
  const help=nodes.get("execution-inputs").children.flatMap(label=>label.children).find(child=>child.id===custom.getAttribute("aria-describedby"));
  assert.equal(help.tagName,"SMALL");assert.equal(help.textContent,"<img src=x onerror=alert(1)>\nProvide useful context. 第二行");
  assert.equal(help.children.length,0);assert.equal(help.hidden,false);
  assert.equal(fields.find(f=>f.name==="task_title").getAttribute("aria-describedby"),undefined);
  fields[1].value="First line\n第二行";
  await nodes.get("execution-form").onsubmit({preventDefault(){}});await settle();
  assert.equal(nodes.get("executions").children[0].children[1].children[0].textContent,submitted.execution_id,"new entry uses the application execution ID");
  assert.equal(submitted.inputs.task_description,"First line\n第二行");assert.equal(submitted.repository,"empty");assert.equal(submitted.workflow,"maintenance");assert.equal(submitted.inputs.task_title,"Fix it");assert.equal(nodes.get("execution-dialog").open,false);assert(location.pathname.startsWith("/repositories/empty/executions/"));
  // A gesture joins the selection's pending output request, including its failure.
  const delayOutput = executionId => {
    let resolve, reject;
    const promise = new Promise((done, fail) => { resolve=done;reject=fail; });
    outputDelay={path:`/api/executions/${executionId}/events`,promise};
    return {resolve,reject};
  };
  const pull = () => {
    main.listeners.touchstart(touch(0));main.listeners.touchmove(touch(100));
    return main.listeners.touchend();
  };
  let delayed=delayOutput("old");
  let beforeOutput=outputRequests.length;
  location.pathname="/repositories/homelab/executions/old";listeners.popstate();await settle();
  let completed=false;
  const pendingPull=pull().then(()=>{completed=true;});await settle();
  assert.equal(completed,false,"pull waits for saved output already loading during navigation");
  assert.equal(nodes.get("refresh-message").textContent,"Refreshing…");
  assert.match(nodes.get("refresh-feedback").className,/refreshing/);
  assert.equal(nodes.get("dashboard-content").style.getPropertyValue("--refresh-offset"),"64px");
  assert.equal(nodes.get("dashboard-content").dataset.pulling,"false");
  await pull();await settle();
  assert.equal(outputRequests.length,beforeOutput+1,"repeated pulls do not duplicate pending output requests");
  delayed.resolve();await pendingPull;await settle();
  assert.equal(nodes.get("title").textContent,"Old task");
  assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,625);
  assert.equal(nodes.get("refresh-feedback").hidden,true,"loading clears after output completes");
  assert.equal(nodes.get("dashboard-content").style.getPropertyValue("--refresh-offset"),"0px");

  delayed=delayOutput("new");beforeOutput=outputRequests.length;
  location.pathname="/repositories/homelab/executions/new";listeners.popstate();await settle();
  const failingPull=pull();await settle();
  assert.equal(nodes.get("refresh-message").textContent,"Refreshing…");
  assert.equal(outputRequests.length,beforeOutput+1);
  delayed.reject(new Error("Output unavailable"));await failingPull;await settle();
  assert.match(nodes.get("refresh-message").textContent,/Refresh failed.*retry.*Saved output Output unavailable/);
  assert.doesNotMatch(nodes.get("refresh-feedback").className,/refreshing/);
  outputDelay=null;
  await pull();await settle();
  assert.equal(nodes.get("refresh-feedback").hidden,true,"failed output can be retried by pulling again");
  assert.equal(outputRequests.length,beforeOutput+2);
  assert.equal(nodes.get("entries").children.filter(n=>n.tagName==="ARTICLE").length,104);
});
