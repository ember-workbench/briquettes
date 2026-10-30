import test from "node:test";
import assert from "node:assert/strict";
import { submissionBody, submitExecution, validateInputs, SubmissionAttempt } from "./static/submission.mjs";

test("submission uses configured IDs and preserves a stable attempt ID", async () => {
  const values={task_title:"fix",working_branch:"fix/task"};
  assert.deepEqual(submissionBody("homelab","maintenance",values,"job-1"),{repository:"homelab",workflow:"maintenance",inputs:values,execution_id:"job-1"});
  let sent;
  const accepted=await submitExecution({repositoryID:"homelab",workflowID:"maintenance",values,executionID:"job-1",fetchImpl:async(path,options)=>{
    assert.equal(path,"/api/executions");assert.equal(options.method,"POST");assert.equal(options.headers.Authorization,undefined);sent=JSON.parse(options.body);
    return {ok:true,json:async()=>({execution_id:"job-1",status_url:"/api/executions/job-1"})};
  }});
  assert.equal(sent.repository,"homelab");assert.equal(accepted.execution_id,"job-1");
});

test("validation checks workflow-declared fields and types", () => {
  const fields={task_title:{type:"string",required:true},working_branch:{type:"git_branch",required:true},issue_url:{type:"url",required:false}};
  assert.equal(validateInputs(fields,{task_title:"fix",working_branch:"fix/task"}),null);
  assert.match(validateInputs(fields,{task_title:" ",working_branch:"fix/task"}),/task/);
  assert.match(validateInputs(fields,{task_title:"fix",working_branch:"bad branch"}),/working_branch/);
  assert.match(validateInputs(fields,{task_title:"fix",working_branch:"fix/task",issue_url:"invalid"}),/issue_url/);
  assert.match(validateInputs(fields,{task_title:"fix",working_branch:"fix/task",unknown:"x"}),/unknown/);
});

test("failed submissions expose server errors without discarding the caller's values", async () => {
  const values={task_title:"fix"};
  await assert.rejects(submitExecution({repositoryID:"homelab",workflowID:"maintenance",values,fetchImpl:async()=>({ok:false,status:400,json:async()=>({error:"missing working_branch"})})}),/missing working_branch/);
  assert.equal(values.task_title,"fix");
  await assert.rejects(submitExecution({fetchImpl:async()=>{throw new Error("offline")}}),/offline/);
});

test("an in-flight submission is not duplicated and lost-response retries reuse its identity", async () => {
  const attempt=new SubmissionAttempt(()=>"stable-id");
  const ids=[];let release;
  const options={repositoryID:"homelab",workflowID:"maintenance",values:{task_title:"fix"},fetchImpl:async(_path,request)=>{
    ids.push(JSON.parse(request.body).execution_id);
    await new Promise(resolve=>release=resolve);
    throw new Error("response lost");
  }};
  const pending=attempt.submit(options);
  assert.equal(await attempt.submit(options),null);
  release();await assert.rejects(pending,/response lost/);
  const result=attempt.submit({...options,fetchImpl:async(_path,request)=>{ids.push(JSON.parse(request.body).execution_id);return {ok:true,json:async()=>({execution_id:"stable-id"})}}});
  assert.equal((await result).execution_id,"stable-id");
  assert.deepEqual(ids,["stable-id","stable-id"]);
});
