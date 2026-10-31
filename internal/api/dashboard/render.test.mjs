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
  return {state,paint,entries,activity:nodes.get("activity"),statusBadge:nodes.get("status"),title:nodes.get("title"),metadata:nodes.get("metadata"),pipeline:nodes.get("pipeline"),warnings:nodes.get("detail-warnings"),workflowPanel:nodes.get("workflow-panel"),followState:nodes.get("follow-state"),stateJSON:nodes.get("execution-state-json"),stateDetails:nodes.get("execution-state")};
}
const event=(id,cursor,step='code')=>({id,cursor:String(cursor),generation:1,execution_id:'job-1',session_id:'session-1',visit_id:'execution-1',source_sequence:cursor,step_id:step,visit:1,source:'codex',type:'command.completed',payload:{item:{id,command:'git status',output:'saved output'}}});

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
 state.detail={visits:[{id:'execution-1',step_id:'implement',visit:1,state:'running'}],sessions:[
  {id:'one',visit_id:'execution-1',worker_id:'coder',step_id:'implement',visit:1,model:{backend:'codex',requested_model:'requested-model',reasoning_effort:'high'}},
  {id:'two',visit_id:'execution-1',worker_id:'reviewer',step_id:'review',visit:1,model:{backend:'codex',requested_model:'review-model',reported_model:'provider-model',reasoning_effort:'medium'}},
  {id:'other',visit_id:'other-execution',model:{requested_model:'unrelated'}},
  {id:'legacy',visit_id:'execution-1',model:{backend:'codex'}},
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

test('execution heading uses public workflow metadata and keeps the ID in metadata',()=>{
 const {state,paint,title,metadata}=fixture();
 state.executions.set('job-1',{execution_id:'job-1',workflow:'software-change'});
 paint();
 assert.equal(title.textContent,'software-change');
 assert.equal(metadata.children[0].textContent,'job-1');
 state.status={execution_id:'job-1',workflow:'review',state:'running'};paint();
 assert.equal(title.textContent,'review');
 state.executions.clear();state.detail=null;state.status=null;paint();
 assert.equal(title.textContent,'Workflow execution');
 selectExecution(state,'example','');paint();
 assert.equal(title.textContent,'Your workflow activity, live.');
});

test('observation warnings expose application gaps without internal collector errors',()=>{
 const {state,paint,activity,warnings}=fixture();
 state.detail={observation_status:'collecting',visits:[{id:'visit-1',step_id:'implement',visit:1,state:'running'}]};
 paint();
 assert.equal(activity.children.filter(n=>n.tagName==='DETAILS').length,1);
 assert.equal(warnings.textContent,'');
 state.detail.observation_status='incomplete';paint();
 assert.match(warnings.textContent,/observation is incomplete/);
 state.detail.observation_status='complete';paint();
 assert.equal(warnings.textContent,'');
});

test('activity groups attempts, sessions and pending work by opaque visit and preserves expanded state',()=>{
 const {state,paint,activity,stateJSON,stateDetails}=fixture();
 state.detail={execution:{execution_id:'job-1'},observation_status:'collecting',current_visit_id:'second',visits:[
  {id:'first',step_id:'implement',visit:1,state:'completed'},
  {id:'second',step_id:'implement',visit:1,state:'running'},
 ],attempts:[{id:'a',visit_id:'second',operation:'agent.implement',phase:'run',attempt:2,state:'running',worker_observed:true}],
 sessions:[{id:'retry',visit_id:'second',state:'running',capture_status:'capturing',model:{requested_model:'<script>model</script>'}}],
 pending_operations:[{visit_id:'second',operation:'agent.implement',phase:'finalize',attempt:2,state:'queued',observed_at:'2026-10-29T00:00:00Z'}]};
 paint();
 assert.equal(activity.children[0].children.length,1,'unrelated visit has no retry evidence');
 const lines=activity.children[1].children.map(n=>n.textContent);
 assert.ok(lines.some(s=>s.includes('run · attempt 2 · running · worker observed')));
 assert.ok(lines.some(s=>s.includes('Session retry')&&s.includes('running')));
 assert.ok(lines.some(s=>s.includes('finalize · attempt 2 · queued')));
 activity.children[1].open=true;paint();
 assert.equal(activity.children[1].open,true);
 assert.equal(stateDetails.open,false,'execution state starts collapsed');
 assert.deepEqual(JSON.parse(stateJSON.textContent),state.detail);
 assert.equal(stateJSON.children.length,0,'JSON uses safe text, including agent strings');
 stateDetails.open=true;paint();assert.equal(stateDetails.open,true);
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

test('journey preserves chronological visits and trusts the server current visit',()=>{
 const {state,paint,pipeline}=fixture();
 state.detail={current_visit_id:'second',visits:[
  {id:'first',step_id:'implement',visit:1,state:'running'},
  {id:'second',step_id:'implement',visit:1,state:'running'},
  {id:'checks',step_id:'checks',visit:1,state:'completed'},
  {id:'third',step_id:'implement',visit:2,state:'running'},
 ]};
 state.status={execution_progress:{stage:'running',step:'implement',visit:2,worker:'coder'}};
 paint();
 assert.deepEqual(pipeline.children.map(n=>n.children[1].textContent),['implement · visit 1','implement · visit 1','checks · visit 1','implement · visit 2']);
 assert.deepEqual(pipeline.children.map(n=>n.className),['step','step current','step','step']);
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

test('unchanged workflow state retains activity and pipeline nodes while output grows',()=>{
 const {state,paint,pipeline,activity}=fixture();
 state.detail={observation_status:'collecting',current_visit_id:'visit-1',visits:[{id:'visit-1',step_id:'implement',visit:1,state:'running'}],sessions:[]};
 paint();const step=pipeline.children[0],visit=activity.children[0];visit.open=true;
 state.detail=structuredClone(state.detail);applyEvent(state,event('one',1));paint();
 assert.equal(pipeline.children[0],step);
 assert.equal(activity.children[0],visit);
 assert.equal(visit.open,true);
 state.detail.visits[0].state='completed';delete state.detail.current_visit_id;paint();
 assert.notEqual(pipeline.children[0],step);
 assert.equal(pipeline.children[0].children[0].textContent,'✓');
});

test('session capture warnings use explicit server status independently of lifecycle state',()=>{
 const {state,paint,warnings}=fixture();
 state.detail={observation_status:'collecting',sessions:[{id:'active',state:'running',capture_status:'capturing'}]};
 for(const lifecycle of ['running','accepted','exited','rejected','completed']) {
  state.detail.sessions[0].state=lifecycle;paint();
  assert.equal(warnings.textContent,'',`${lifecycle} can still be capturing`);
 }
 state.detail.sessions[0].capture_status='incomplete';paint();
 assert.match(warnings.textContent,/Session active: capture incomplete/);
 state.detail.sessions[0].capture_status='complete';paint();assert.equal(warnings.textContent,'');
 state.detail.sessions[0].state='running';state.detail.sessions[0].capture_status='incomplete';paint();
 assert.match(warnings.textContent,/Session active: capture incomplete/,'server capture status alone controls warnings');
 state.detail.sessions[0].capture_status='capturing';state.detail.observation_status='incomplete';paint();
 assert.match(warnings.textContent,/observation is incomplete/);
});
