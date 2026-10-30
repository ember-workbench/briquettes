/* Interactive, local-only design mock. No API calls or real job submissions. */
(() => {
  const $ = id => document.getElementById(id);
  const escape = value => String(value ?? '').replace(/[&<>"']/g, character => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[character]));
  const tasks = [
    { id:'task-24', title:'Save work before starting it', description:'Let users save the New Run form as a task without starting execution.\n\nList tasks in the left pane. Open task details or execution output in the right pane. Starting a task saves its inputs and begins execution.', workflow:'new-feature', branch:'feat/saved-tasks', updated:'Edited 8 minutes ago' },
    { id:'task-23', title:'Improve worker recovery messages', description:'Make recovery messages explain which activity failed and what will happen when the worker resumes.', workflow:'maintenance', branch:'fix/worker-recovery', updated:'Edited yesterday' },
    { id:'task-22', title:'Document workflow inputs', description:'Document required inputs, defaults, and repository-local workflow selection. Include a complete submission example.', workflow:'maintenance', branch:'docs/workflow-inputs', updated:'Edited 2 hours ago' }
  ];
  const runs = [
    {id:'job-142',task:'task-24',state:'running',time:'Started 4 minutes ago',workflow:'new-feature',title:tasks[0].title,branch:tasks[0].branch},
    {id:'job-141',task:'task-23',attempt:1,state:'completed',time:'Yesterday · 16:20',workflow:'maintenance',title:tasks[1].title,branch:tasks[1].branch}
  ];
  let selection={task:'task-24',tab:'run'}, creating=false, taskFilter='doing';
  const related = id => runs.filter(run=>run.task===id);
  const isDone = task => related(task.id)[0]?.state==='completed';
  const taskGroup = task => isDone(task)?'done':related(task.id)[0]?.state==='running'?'doing':'todo';
  const visibleTasks = () => tasks.filter(task=>taskGroup(task)===taskFilter);
  const label = state => state[0].toUpperCase()+state.slice(1);
  const dot = state => `<span class="dot ${escape(state)}" aria-hidden="true"></span>`;
  $('repository').innerHTML='<option>briquettes</option><option>homelab</option>';
  $('repository').onchange=()=>{$('repository').value='briquettes';};
  $('runs-link').remove();
  $('new-run').textContent='＋ New task'; $('new-run').disabled=false;
  const listHeading=document.querySelector('.section-label');
  listHeading.className='task-list-tabs task-view-tabs';listHeading.setAttribute('role','tablist');listHeading.setAttribute('aria-label','Task status');
  listHeading.innerHTML='<button type="button" class="agent-tab" id="todo-tab" role="tab" aria-controls="runs" aria-selected="false">To Do <span class="count" id="todo-count"></span></button><button type="button" class="agent-tab" id="doing-tab" role="tab" aria-controls="runs" aria-selected="true">Doing <span class="count" id="doing-count"></span></button><button type="button" class="agent-tab" id="done-tab" role="tab" aria-controls="runs" aria-selected="false">Done <span class="count" id="done-count"></span></button>';
  $('todo-tab').onclick=()=>changeFilter('todo');$('doing-tab').onclick=()=>changeFilter('doing');$('done-tab').onclick=()=>changeFilter('done');
  $('runs').setAttribute('aria-label','Repository tasks');
  $('runs').setAttribute('role','tabpanel');
  function changeFilter(filter){taskFilter=filter;const first=visibleTasks()[0];selection=first?{task:first.id,tab:related(first.id).length?'run':'details'}:{task:null,tab:'details'};render();}
  function sidebar(){
    for(const group of ['todo','doing','done']){$(group+'-tab').setAttribute('aria-selected',String(taskFilter===group));$(group+'-count').textContent=tasks.filter(task=>taskGroup(task)===group).length;}
    $('runs').setAttribute('aria-labelledby',taskFilter+'-tab');
    $('runs').innerHTML=visibleTasks().map(task=>{
      const attempts=related(task.id), latest=attempts[0];
      const status=latest?(latest.state==='completed'?'Done':label(latest.state)):'Draft';
      return `<button type="button" class="run" data-task="${task.id}" aria-pressed="${selection.task===task.id}"><span class="run-title">${escape(task.title)}</span><span class="run-top"><span class="run-id">${task.id}</span>${latest?dot(latest.state):'<span class="dot unknown" aria-hidden="true"></span>'}</span><span class="run-time">${status} · ${escape(task.workflow)}</span></button>`;
    }).join('')||'<p class="task-empty">'+(taskFilter==='done'?'No completed tasks yet.':taskFilter==='doing'?'No tasks running.':'No tasks to do.')+'</p>';
    $('runs').querySelectorAll('[data-task]').forEach(button=>button.onclick=()=>{selection={task:button.dataset.task,tab:related(button.dataset.task).length?'run':'details'};render();});
    $('list-message').textContent='Sample data · interactive mock';
  }
  function fields(task,prefix){
    return `<label class="field">Workflow<select id="${prefix}-workflow"><option value="new-feature" ${task.workflow==='new-feature'?'selected':''}>New feature</option><option value="maintenance" ${task.workflow==='maintenance'?'selected':''}>Maintenance</option></select><small>Implement a repository change and submit it for review.</small></label><label class="field">Task title<input id="${prefix}-title" value="${escape(task.title)}" placeholder="Summarize the requested change" required></label><label class="field">Task description<textarea id="${prefix}-description" placeholder="Describe the change you want the agents to make…">${escape(task.description)}</textarea></label><label class="field">Working branch<input id="${prefix}-branch" value="${escape(task.branch)}" placeholder="feat/requested-change"></label>`;
  }
  function readFields(prefix,task){Object.assign(task,{title:$(prefix+'-title').value,description:$(prefix+'-description').value,workflow:$(prefix+'-workflow').value,branch:$(prefix+'-branch').value,updated:'Edited just now'});}
  function renderTask(task){
    const started=related(task.id).length>0;
    $('task-content').innerHTML=`<form id="task-editor" class="task-form-panel"><div class="dialog-body">${fields(task,'edit')}</div><div class="dialog-footer"><span id="save-notice" class="caption" role="status">${started?'These details were saved when the task started.':'Saved task · not started'}</span><div class="dialog-actions">${started?'<button class="secondary" type="button" id="view-run">View run →</button>':'<button class="secondary" type="button" id="save-task">Save task</button><button class="primary" type="submit">Start task →</button>'}</div></div></form>`;
    if(started){$('task-editor').querySelectorAll('input, textarea, select').forEach(field=>field.disabled=true);$('view-run').onclick=()=>{selection.tab='run';render();};}
    else{$('save-task').onclick=()=>{readFields('edit',task);render();$('save-notice').textContent='Task saved · not started';};$('task-editor').oninput=()=>{$('save-notice').textContent='Unsaved changes';};}
    $('task-editor').onsubmit=event=>{event.preventDefault();if(!started){readFields('edit',task);start(task);}};
  }
  function renderRun(task,run){
    const running=run.state==='running',failed=run.state==='failed';
    const entries=running?[
      ['14:32:04','Agent','I’m adding saved tasks around the existing submission path. Each run will retain the inputs accepted when it started.'],
      ['14:32:07','Command · completed','$ rg -n "prepareSubmission|AcceptedSnapshot" internal/\ninternal/api/submission.go:63: prepareSubmission(...)'],
      ['14:32:12','Agent','The execution snapshot already freezes submitted inputs. I’m connecting the task to its run and adding the details and output views.'],
      ['14:32:28','Files changed','M  api/openapi.yaml\nA  internal/tasks/service.go\nA  internal/tasks/repository.go'],
      ['14:32:31','Command · running','$ go test ./internal/tasks/...\nWaiting for command output…']
    ]:failed?[
      ['11:10:06','Agent','I’ll implement saved tasks and connect them to workflow submission.'],
      ['11:12:43','Agent','The candidate has been pushed for CI.'],
      ['11:16:02','Activity failed','CI reported a contract validation failure. This execution stopped; its accepted inputs and output remain available.']
    ]:[['16:20:08','Agent','Worker recovery messages now describe the failed phase and retry behavior.'],['16:21:02','Command · completed','$ go test ./internal/agent/...\nok  internal/agent  0.218s'],['16:24:19','Review approved','The requested behavior is implemented and checks passed.']];
    $('task-content').innerHTML=`<div class="run-context"><code>${run.id}</code><span>${escape(run.branch)}</span><span>${run.time}</span></div><details class="workflow" aria-label="Observed workflow state"><summary class="workflow-header"><h2 class="eyebrow">Workflow activity</h2><span class="caption">${running?'Implement · visit 1':failed?'Stopped during CI':'Review approved'}</span></summary><div class="pipeline"><span class="step"><span class="step-icon">✓</span>Implement</span><span class="step"><span class="step-icon">${failed?'×':'·'}</span>CI</span><span class="step">Review</span></div><div class="activity">${running?'ImplementV1 · coder · visit 1 · attempt 1':failed?'InspectGitHubCIV1 · failed':'Workflow completed'}</div></details><section class="output" aria-label="Agent output"><div class="output-bar"><h2 class="output-title"><span class="prompt-symbol">&gt;_</span>Agent output</h2><nav class="agent-tabs" aria-label="Agent visits"><button type="button" class="agent-tab" aria-selected="true">implement-1</button>${running?'':'<button type="button" class="agent-tab" id="review-tab">review-1</button>'}</nav><span class="live">${running?'● Live':'Saved output'}</span></div><div class="output-scroll"><div class="entries">${entries.map(([time,name,text])=>`<article class="entry"><span class="timestamp">${time}</span><div><div class="entry-label ${name.startsWith('Command')?'command':name==='Files changed'?'files':name==='Activity failed'?'error':''}">${name}</div>${name.startsWith('Command')||name==='Files changed'?`<pre class="command-block">${escape(text)}</pre>`:`<div class="message">${escape(text)}</div>`}</div></article>`).join('')}</div></div><div class="output-footer"><span>${running?'Following latest output':'Recorded output'}</span><span>codex · ${run.id}</span></div></section><div class="details-bottom"><span>Run inputs frozen at submission</span><span>All times local</span></div>`;
    const badge=document.createElement('span');badge.className='badge '+run.state;badge.textContent=label(run.state);document.querySelector('.run-context').append(badge);
    if($('review-tab'))$('review-tab').onclick=()=>{document.querySelector('.entries').innerHTML='<article class="entry"><span class="timestamp">16:24:19</span><div><div class="entry-label">Review</div><div class="message">'+(failed?'Review did not run because CI failed.':'The requested behavior is implemented. No changes requested.')+'</div></div></article>';};
  }
  function start(task){if(related(task.id).length)return;const run={id:'job-'+(Math.max(...runs.map(run=>Number(run.id.slice(4))))+1),task:task.id,state:'running',time:'Started just now',workflow:task.workflow,title:task.title,branch:task.branch};runs.unshift(run);taskFilter='doing';selection={task:task.id,tab:'run'};render();}
  function render(){
    if(!selection.task){sidebar();$('crumb').textContent='Tasks';$('main-view').innerHTML='<section class="empty-state"><h1>'+(taskFilter==='done'?'No completed tasks yet.':taskFilter==='doing'?'No tasks running.':'Nothing to do.')+'</h1><p>'+(taskFilter==='done'?'Completed work will appear here.':taskFilter==='doing'?'Start a task from To Do.':'Create a task to get started.')+'</p></section>';return;}
    const task=tasks.find(task=>task.id===selection.task),run=related(task.id)[0],isRun=Boolean(run)&&selection.tab==='run';
    sidebar();$('crumb').textContent='Tasks / '+task.id;
    $('main-view').innerHTML=`<h1 class="mobile-task-title">${escape(task.title)}</h1><nav class="task-view-tabs" role="tablist" aria-label="Task views"><button type="button" class="agent-tab" id="details-tab" role="tab" aria-controls="task-content" aria-selected="${!isRun}">Details</button>${run?`<button type="button" class="agent-tab" id="run-tab" role="tab" aria-controls="task-content" aria-selected="${isRun}">Run${run.state==='running'?' <span class="dot" aria-hidden="true"></span>':''}</button>`:''}</nav><section id="task-content" class="task-content" role="tabpanel" aria-labelledby="${isRun?'run-tab':'details-tab'}"></section>`;
    $('details-tab').onclick=()=>{selection.tab='details';render();};if($('run-tab'))$('run-tab').onclick=()=>{selection.tab='run';render();};
    if(!isRun)renderTask(task);else if(run)renderRun(task,run);else{$('task-content').innerHTML='<section class="empty-state"><h1>Not started</h1><p>This task is saved. Review its details and start it when ready.</p><button type="button" class="secondary" id="review-details">Review task details →</button></section>';$('review-details').onclick=()=>{selection.tab='details';render();};}
  }
  $('new-run').onclick=()=>{creating=true;$('run-dialog-title').textContent='New task';$('run-repository').textContent='briquettes';document.querySelector('#run-dialog .dialog-body').innerHTML=fields({title:'',description:'',workflow:'new-feature',branch:''},'new');document.querySelector('#run-dialog .dialog-footer').innerHTML='<span class="caption">Base branch · main</span><div class="dialog-actions"><button class="secondary" id="save-new" type="button">Save task</button><button class="primary" type="submit">Create & start →</button></div>';$('save-new').onclick=()=>create(false);$('run-dialog').showModal();};
  function create(shouldStart){const task={id:'task-'+(Math.max(...tasks.map(task=>Number(task.id.slice(5))))+1)};if(!$('new-title').value.trim()){$('new-title').reportValidity();return;}readFields('new',task);tasks.unshift(task);creating=false;taskFilter='todo';$('run-dialog').close();selection={task:task.id,tab:'details'};if(shouldStart)start(task);else render();}
  $('run-form').onsubmit=event=>{event.preventDefault();if(creating)create(true);};$('close-run').onclick=()=>{$('run-dialog').close();creating=false;};
  render();
})();
