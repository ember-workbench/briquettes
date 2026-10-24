import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

// Minimal browser boundary for exercising the real application without a DOM dependency.
class Element {
  constructor(tag="div") { this.tagName=tag.toUpperCase();this.children=[];this.dataset={};this.attributes={};this.listeners={};this.value="";this.hidden=false;this.open=false;this.scrollTop=0;this.scrollHeight=1000;this.clientHeight=300;this.textContent=""; }
  append(...nodes) {for(const node of nodes)if(node?.tagName==="FRAGMENT")this.children.push(...node.children);else this.children.push(node);}
  replaceChildren(...nodes) {this.children=[];this.append(...nodes);if(this.tagName==="SELECT")this.value=this.children[0]?.value??"";}
  get childNodes(){return this.children;}
  setAttribute(key,value){this.attributes[key]=value;}
  getAttribute(key){return this.attributes[key];}
  addEventListener(name,callback){this.listeners[name]=callback;}
  querySelectorAll(selector){const matches=[];for(const child of this.children){if(typeof child!=="object")continue;if(selector==="details[open]"&&child.tagName==="DETAILS"&&child.open)matches.push(child);if(selector==="[data-workflow-input]"&&child.dataset?.workflowInput)matches.push(child);matches.push(...(child.querySelectorAll?.(selector)??[]));}return matches;}
  showModal(){this.open=true;}
  close(){this.open=false;this.listeners.close?.();}
}
const settle=async()=>{for(let i=0;i<12;i++)await new Promise(resolve=>setImmediate(resolve));};

test("dashboard selects the newest paged run, handles empty repositories, and submits the selected named workflow", async t=>{
  const html=await readFile(new URL("./static/index.html",import.meta.url),"utf8");
  const nodes=new Map([...html.matchAll(/\bid="([^"]+)"/g)].map(match=>[match[1],new Element()]));
  nodes.get("repository").tagName="SELECT";nodes.get("workflow-select").tagName="SELECT";
  const document={hidden:false,getElementById:id=>{assert(nodes.has(id),`missing DOM element ${id}`);return nodes.get(id);},querySelector:selector=>nodes.get(selector.slice(1)),createElement:tag=>new Element(tag),createDocumentFragment:()=>new Element("fragment"),createTextNode:text=>({textContent:text}),addEventListener(){}};
  const listeners={},location={href:"http://localhost/",pathname:"/"};
  const history={pushState(_state,_title,path){location.pathname=path;location.href="http://localhost"+path;},replaceState(...args){this.pushState(...args);}};
  let submitted;const pages=[];
  const fetch=async(path,options={})=>{
    const url=new URL(path,"http://localhost");let body;
    if(url.pathname==="/api/repositories")body={items:[{id:"homelab",url:"https://github.com/example/homelab.git",base_branch:"main",workflows:["maintenance"]},{id:"empty",url:"https://github.com/example/empty.git",base_branch:"main",workflows:["maintenance"]}],next_cursor:""};
    else if(url.pathname.endsWith("/workflows"))body={items:[{id:"maintenance",template:"software-change",description:"Choose for <script>changes</script>\n第二行",inputs:{task_title:{type:"string",required:true},task_description:{type:"string",required:false},working_branch:{type:"git_branch",required:true},custom_context:{type:"string",required:false,default:"example",description:"<img src=x onerror=alert(1)>\nProvide useful context. 第二行"}}}]};
    else if(url.pathname==="/api/jobs"&&options.method==="POST"){submitted=JSON.parse(options.body);body={job_id:submitted.job_id,status_url:"/api/jobs/"+submitted.job_id};}
    else if(url.pathname==="/api/jobs"){
      const cursor=url.searchParams.get("cursor");pages.push(cursor);
      const items=url.searchParams.get("repository").includes("/empty.git")?[]:cursor==="0"?[{id:"old",accepted_snapshot:{inputs:{task:"Old task"}},workflow:"maintenance",state:"completed",started_at:"2026-10-20T00:00:00Z"}]:cursor==="1"?[{id:"new",accepted_snapshot:{inputs:{task_title:"New title",task_description:"Long description"}},workflow:"maintenance",state:"completed",started_at:"2026-10-23T00:00:00Z"}]:[];
      body={items,next_cursor:cursor==="0"?"1":"2"};
    } else if(url.pathname.endsWith("/history"))body={job:{id:url.pathname.split("/")[3],workflow:"maintenance",state:"completed"},executions:[],visits:[],attempts:[],sessions:[]};
    else body={job_id:url.pathname.split("/").at(-1),state:"completed"};
    return new Response(JSON.stringify(body),{status:200,headers:{"Content-Type":"application/json"}});
  };
  const replacements={document,location,history,fetch,window:{addEventListener:(name,fn)=>listeners[name]=fn},Option:class extends Element{constructor(text,value){super("option");this.textContent=text;this.value=value;}},EventSource:class{static CLOSED=2;addEventListener(){}close(){}},ResizeObserver:class{observe(){}},setInterval:()=>0};
  const previous=new Map(Object.keys(replacements).map(key=>[key,globalThis[key]]));
  Object.assign(globalThis,replacements);
  t.after(()=>{for(const [key,value]of previous){if(value===undefined)delete globalThis[key];else globalThis[key]=value;}listeners.pagehide?.();});
  await import("./static/app.mjs");await settle();
  assert.equal(location.pathname,"/repositories/homelab/runs/new");assert(pages.includes("1"));assert.equal(nodes.get("title").textContent,"new");
  assert.deepEqual(nodes.get("runs").children.map(run=>run.children.find(child=>child.className==="run-title").textContent),["New title","Old task"]);
  nodes.get("repository").onchange({target:{value:"empty"}});await settle();
  assert.equal(location.pathname,"/repositories/empty/runs");assert.equal(nodes.get("empty-state").hidden,false);assert.equal(nodes.get("empty-new-run").hidden,false);
  await nodes.get("empty-new-run").onclick();await settle();
  assert.equal(nodes.get("run-dialog").open,true);assert.equal(nodes.get("workflow-select").value,"maintenance");
  const fields=nodes.get("run-inputs").querySelectorAll("[data-workflow-input]");fields.find(f=>f.name==="task_title").value="Fix it";fields.find(f=>f.name==="working_branch").value="fix/task";
  assert.equal(fields[0].name,"task_title");assert.equal(fields[0].tagName,"INPUT");
  assert.equal(fields[1].name,"task_description");assert.equal(fields[1].tagName,"TEXTAREA");assert.equal(fields[1].required,false);
  assert.equal(nodes.get("workflow-description").textContent,"Choose for <script>changes</script>\n第二行");
  assert.equal(nodes.get("workflow-description").hidden,false);
  const custom=fields.find(f=>f.name==="custom_context");
  assert.equal(custom.value,"example");
  const help=nodes.get("run-inputs").children.flatMap(label=>label.children).find(child=>child.id===custom.getAttribute("aria-describedby"));
  assert.equal(help.tagName,"SMALL");assert.equal(help.textContent,"<img src=x onerror=alert(1)>\nProvide useful context. 第二行");
  assert.equal(help.children.length,0);assert.equal(help.hidden,false);
  assert.equal(fields.find(f=>f.name==="task_title").getAttribute("aria-describedby"),undefined);
  fields[1].value="First line\n第二行";
  await nodes.get("run-form").onsubmit({preventDefault(){}});await settle();
  assert.equal(submitted.inputs.task_description,"First line\n第二行");assert.equal(submitted.repository,"empty");assert.equal(submitted.workflow,"maintenance");assert.equal(submitted.inputs.task_title,"Fix it");assert.equal(nodes.get("run-dialog").open,false);assert(location.pathname.startsWith("/repositories/empty/runs/"));
  location.pathname="/repositories/homelab/runs/old";listeners.popstate();await settle();assert.equal(nodes.get("title").textContent,"old");
});
