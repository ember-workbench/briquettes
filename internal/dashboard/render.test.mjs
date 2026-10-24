import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {Element} from './dom-test-helper.mjs';
import {createState,selectJob,applyEvent} from './static/state.mjs';
import {render} from './static/render.mjs';

const html=readFileSync(new URL('./static/index.html',import.meta.url),'utf8');
function fixture(){
  const nodes=new Map([...html.matchAll(/\bid="([^"]+)"/g)].map(m=>[m[1],new Element()]));
  const doc={querySelector:s=>nodes.get(s.slice(1)),createElement:tag=>new Element(tag),createDocumentFragment:()=>new Element('fragment')};
  const state=createState();selectJob(state,'example','job-1');
  const paint=()=>render(doc,state,{});
  const entries=nodes.get('entries');
  return {state,paint,entries};
}
const event=(id,cursor,step='code')=>({id,cursor:String(cursor),generation:1,job_id:'job-1',session_id:'session-1',execution_id:'execution-1',source_sequence:cursor,step_id:step,visit:1,source:'codex',type:'command.completed',payload:{item:{id,command:'git status',aggregated_output:'saved output'}}});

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
 const update=event('one',3);update.payload.item.aggregated_output='updated';applyEvent(state,update);paint();
 const rows=entries.children.filter(n=>n.tagName==='ARTICLE');
 assert.equal(rows[0],two);assert.notEqual(rows[1],one);
 assert.equal(rows[1].children[1].children[1].textContent,'$ git status\nupdated');
 assert.equal(rows[1].children[1].children.find(n=>n.tagName==='DETAILS').open,true);
});
test('eviction reconciles groups and selection clears old nodes',()=>{
 const {state,paint,entries}=fixture();applyEvent(state,event('old',1,'old'));paint();
 for(let i=2;i<=2001;i++)applyEvent(state,event('event-'+i,i,'new'));
 paint();assert.equal(entries.children.filter(n=>n.tagName==='ARTICLE').length,2000);
 assert.deepEqual(entries.children.filter(n=>n.className==='group-label').map(n=>n.textContent),['new · visit 1']);
 selectJob(state,'example','job-2');paint();assert.equal(entries.children.length,0);
});
