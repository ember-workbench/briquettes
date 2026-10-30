import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {Element} from './dom-test-helper.mjs';
import {createState,selectExecution,applyEvent} from './static/state.mjs';
import {render,visitPresentation} from './static/render.mjs';
import {capturePosition,restorePosition,createReadingPositions} from './static/viewport.mjs';

const html=readFileSync(new URL('./static/index.html',import.meta.url),'utf8');
function fixture(){
  const nodes=new Map([...html.matchAll(/\bid="([^"]+)"/g)].map(m=>[m[1],new Element()]));
  const doc={querySelector:s=>nodes.get(s.slice(1)),createElement:tag=>new Element(tag),createDocumentFragment:()=>new Element('fragment')};
  const state=createState();selectExecution(state,'example','job-1');
  const paint=()=>render(doc,state,{});
  const entries=nodes.get('entries');
  return {state,paint,entries,activity:nodes.get("activity"),statusBadge:nodes.get("status"),title:nodes.get("title"),metadata:nodes.get("metadata"),pipeline:nodes.get("pipeline"),warnings:nodes.get("detail-warnings"),workflowPanel:nodes.get("workflow-panel"),followState:nodes.get("follow-state")};
}
const event=(id,cursor,step='code')=>({id,cursor:String(cursor),generation:1,execution_id:'job-1',session_id:'session-1',temporal_execution_id:'execution-1',source_sequence:cursor,step_id:step,visit:1,source:'codex',type:'command.completed',payload:{item:{id,command:'git status',output:'saved output'}}});

test('appending output preserves existing entries and expanded details',()=>{
 const {state,paint,entries}=fixture();applyEvent(state,event('one',1));paint();
 const first=entries.children.find(n=>n.tagName==='ARTICLE');
 const details=first.children[1].children.find(n=>n.tagName==='DETAILS');details.open=true;
 applyEvent(state,event('two',2));paint();
 assert.equal(entries.children.find(n=>n.tagName==='ARTICLE'),first);
 assert.equal(details.open,true);assert.equal(entries.children.filter(n=>n.tagName==='ARTICLE').length,2);
});
test('provider phase replacements preserve other entries and replace changed output',()=>{
 const {state,paint,entries}=fixture();applyEvent(state,event('one',1));applyEvent(state,event('two',2));paint();
 const [one,two]=entries.children.filter(n=>n.tagName==='ARTICLE');
 one.children[1].children.find(n=>n.tagName==='DETAILS').open=true;
 const update=event('one',3);update.payload.item.output='updated';applyEvent(state,update);paint();
 const rows=entries.children.filter(n=>n.tagName==='ARTICLE');
 assert.equal(rows[0],two);assert.notEqual(rows[1],one);
 assert.equal(rows[1].children[1].children[1].textContent,'$ git status\nupdated');
 assert.equal(rows[1].children[1].children.find(n=>n.tagName==='DETAILS').open,true);
});
test('paused command anchors survive phase replacement during live output, refresh, and return navigation',async t=>{
 for(const mode of ['live','refresh','return'])await t.test(mode,()=>{
  const {state,paint,entries}=fixture();
  const scroll={scrollTop:250,getBoundingClientRect:()=>({top:100})};
  let precedingHeight=200;
  const layout=()=>{
   const rows=entries.children.filter(n=>n.tagName==='ARTICLE');
   rows.forEach((row,index)=>{
    row.getBoundingClientRect=()=>({
     top:100+(index===0?0:precedingHeight)-scroll.scrollTop,
     bottom:100+(index===0?precedingHeight:precedingHeight+300)-scroll.scrollTop,
    });
   });
   return rows;
  };
  const earlier=event('earlier',1);
  const started=event('command-started',2);
  started.type='command.started';started.payload.item.id='command';
  applyEvent(state,earlier);applyEvent(state,started);state.follow=false;paint();
  const rows=layout();
  rows[1].children[1].children.find(n=>n.tagName==='DETAILS').open=true;
  const position=capturePosition(scroll,entries);
  assert.deepEqual(position,{top:250,id:'["execution-1","session-1","command"]',offset:-50});
  const positions=createReadingPositions();
  positions.set('example','job-1',{follow:state.follow,position});
  if(mode==='return'){
   selectExecution(state,'example','job-2');paint();
   selectExecution(state,'example','job-1');
   state.follow=positions.get('example','job-1').follow;
   applyEvent(state,earlier);applyEvent(state,started);
  }else if(mode==='refresh'){
   // Snapshot replay can deliver the original phase again before its replacement.
   applyEvent(state,earlier);applyEvent(state,started);
  }
  const completed=event('command-completed',3);
  completed.payload.item.id='command';
  applyEvent(state,completed);precedingHeight=600;paint();
  const updated=layout();
  restorePosition(scroll,entries,positions.get('example','job-1').position);
  assert.equal(updated.length,2,'provider phases remain one displayed command');
  assert.equal(scroll.scrollTop,650,'preserve the command offset instead of the old absolute scrollTop');
  assert.equal(updated[1].getBoundingClientRect().top,50);
  assert.equal(state.follow,false);
  restorePosition(scroll,entries,position);
  assert.equal(scroll.scrollTop,650,'repeated layout restoration does not drift');
  if(mode!=='return')assert.equal(updated[1].children[1].children.find(n=>n.tagName==='DETAILS').open,true);
 });
});
test('eviction reconciles groups and selection clears old nodes',()=>{
 const {state,paint,entries}=fixture();applyEvent(state,event('old',1,'old'));paint();
 for(let i=2;i<=2001;i++)applyEvent(state,event('event-'+i,i,'new'));
 paint();assert.equal(entries.children.filter(n=>n.tagName==='ARTICLE').length,2000);
 assert.deepEqual(entries.children.filter(n=>n.className==='group-label').map(n=>n.textContent),['new · visit 1']);
 selectExecution(state,'example','job-2');paint();assert.equal(entries.children.length,0);
});

test('activity details show requested model and reasoning separately from provider reports',()=>{
 const {state,paint,activity}=fixture();
 state.detail={temporal_executions:[{temporal_execution_id:'execution-1',state:'running',collection_status:'complete'}],sessions:[
  {id:'one',temporal_execution_id:'execution-1',worker_id:'coder',step_id:'implement',visit:1,model:{backend:'codex',requested_model:'requested-model',reasoning_effort:'high'}},
  {id:'two',temporal_execution_id:'execution-1',worker_id:'reviewer',step_id:'review',visit:1,model:{backend:'codex',requested_model:'review-model',reported_model:'provider-model',reasoning_effort:'medium'}},
  {id:'other',temporal_execution_id:'other-execution',model:{requested_model:'unrelated'}},
  {id:'legacy',temporal_execution_id:'execution-1',model:{backend:'codex'}},
 ]};
 paint();
 const detail=activity.children.find(n=>n.tagName==='DETAILS');
 const lines=detail.children.map(n=>n.textContent);
 assert.ok(lines.some(s=>s.includes('coder')&&s.includes('Requested model: requested-model')&&s.includes('Reasoning effort: high')));
 assert.ok(lines.some(s=>s.includes('Requested model: review-model')&&s.includes('Reported model: provider-model')));
 assert.ok(lines.some(s=>s.includes('Requested model: unknown')));
 assert.ok(lines.every(s=>!s.includes('unrelated')&&!s.includes('undefined')));
 assert.ok(lines.find(s=>s.includes('requested-model')).includes('Reported model:')===false);
});

test('selected executions reserve a silent status placeholder until status arrives',()=>{
 const {state,paint,statusBadge}=fixture();
 paint();
 assert.equal(statusBadge.hidden,false);
 assert.equal(statusBadge.textContent,'Loading…');
 assert.equal(statusBadge.getAttribute('aria-hidden'),'true');
 state.status={state:'running'};paint();
 assert.equal(statusBadge.textContent,'running');
 assert.equal(statusBadge.getAttribute('aria-hidden'),'false');
 assert.equal(statusBadge.className,'badge running');
 selectExecution(state,'example','');paint();
 assert.equal(statusBadge.hidden,true);
});

test('execution heading uses the task title and leaves the ID in metadata',()=>{
 const {state,paint,title,metadata}=fixture();
 state.executions.set('job-1',{execution_id:'job-1',accepted_snapshot:{inputs:{task_title:'Configure agent settings'}}});
 state.detail={execution:{execution_id:'job-1',state:'running'}};
 paint();
 assert.equal(title.textContent,'Configure agent settings');
 assert.equal(metadata.children[0].textContent,'job-1');
 state.status={...state.detail.execution,accepted_snapshot:{inputs:{task_title:'Recorded title'}}};paint();
 assert.equal(title.textContent,'Recorded title');
 state.status.accepted_snapshot={inputs:{task:'Legacy title'}};paint();
 assert.equal(title.textContent,'Legacy title');
 state.executions.clear();state.detail=null;state.status=null;paint();
 assert.equal(title.textContent,'Workflow execution');
 selectExecution(state,'example','');paint();
 assert.equal(title.textContent,'Your workflow activity, live.');
});

test('normal collecting is shown once while real collection errors remain visible',()=>{
 const {state,paint,activity,warnings}=fixture();
 state.detail={temporal_executions:[{temporal_execution_id:'execution-1',state:'running',collection_status:'collecting'}]};
 paint();
 assert.equal(activity.children.filter(n=>n.tagName==='DETAILS').length,1);
 assert.equal(warnings.textContent,'');
 state.detail.temporal_executions[0].collection_error='Collector disconnected';paint();
 assert.ok(warnings.textContent.includes('Collector disconnected'));
 state.detail.temporal_executions[0].collection_error='';
 state.detail.temporal_executions[0].collection_status='unavailable';paint();
 assert.ok(warnings.textContent.includes('unavailable'));
 state.detail.temporal_executions[0].collection_status='complete';paint();
 assert.equal(warnings.textContent,'');
});

test('loading and recorded visits use the same step row layout without reopening the panel',()=>{
 const {state,paint,pipeline,workflowPanel}=fixture();
 workflowPanel.open=false;paint();
 assert.equal(pipeline.children[0].className,'step');
 assert.equal(pipeline.getAttribute('aria-busy'),'true');
 assert.equal(pipeline.children[0].children[1].textContent,'Loading step visits…');
 state.detail={visits:[{step_id:'implement',visit:1,result:{outcome:'completed'}}]};paint();
 assert.equal(pipeline.children[0].className,'step');
 assert.equal(pipeline.getAttribute('aria-busy'),'false');
 assert.equal(workflowPanel.open,false);
 workflowPanel.open=true;paint();assert.equal(workflowPanel.open,true);
});

test('journey preserves chronological visits and separates executions',()=>{
 const {state,paint,pipeline}=fixture();
 state.detail={temporal_executions:[{temporal_execution_id:'failed-execution',state:'failed'},{temporal_execution_id:'current-execution',state:'running'}],visits:[
  {temporal_execution_id:'failed-execution',step_id:'implement',visit:1,result:{outcome:'completed'}},
  {temporal_execution_id:'current-execution',step_id:'implement',visit:1,result:{outcome:'completed'}},
  {temporal_execution_id:'current-execution',step_id:'checks',visit:1,result:{outcome:'completed'}},
  {temporal_execution_id:'current-execution',step_id:'implement',visit:2},
 ]};
 state.status={execution_progress:{stage:'running',step:'implement',visit:2,worker:'coder'}};
 paint();
 assert.deepEqual(pipeline.children.filter(n=>n.className.includes('step')).map(n=>n.children[1].textContent),['implement · visit 1','implement · visit 1','checks · visit 1','implement · visit 2']);
 assert.deepEqual(pipeline.children.filter(n=>n.className==='visit-execution').map(n=>n.textContent),['Temporal execution 1 · failed','Temporal execution 2 · running']);
});

test('follow status only describes live following for running executions',()=>{
 const {state,paint,followState}=fixture();
 for(const status of ['completed','failed','canceled','timed_out','terminated','continued']) {
  state.status={state:status};state.follow=true;paint();
  assert.equal(followState.textContent,'End of recorded output');
  state.follow=false;paint();assert.equal(followState.textContent,'Browsing recorded output');
 }
 state.status={state:'running'};state.follow=true;paint();
 assert.equal(followState.textContent,'Following latest output');
 state.follow=false;paint();assert.equal(followState.textContent,'Auto-scroll paused');
 state.status=null;state.follow=true;paint();assert.equal(followState.textContent,'Waiting for output');
});

test('step icons use application state instead of truthy result objects',()=>{
 assert.equal(visitPresentation(null,{step_id:'checks',visit:1,state:'failed',result:{outcome:'failed'}}).icon,'×');
 assert.equal(visitPresentation(null,{step_id:'checks',visit:1,state:'completed'}).icon,'✓');
});
