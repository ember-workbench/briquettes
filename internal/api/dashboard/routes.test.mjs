import test from "node:test";
import assert from "node:assert/strict";
import { repositoryPath, executionPath, parseRoute, loadExecutionPages, newestExecution } from "./static/routes.mjs";

test("repository and execution paths use stable IDs", () => {
  assert.equal(repositoryPath("homelab"), "/repositories/homelab/executions");
  assert.equal(executionPath("homelab", "change-1"), "/repositories/homelab/executions/change-1");
  assert.deepEqual(parseRoute("/repositories/homelab"), {repositoryID:"homelab",executionID:""});
  assert.deepEqual(parseRoute("/repositories/homelab/executions/change-1"), {repositoryID:"homelab",executionID:"change-1"});
  for (const path of ["/api/executions", "/repositories/a/metrics", "/repositories/a/executions/job/extra", "/repositories/a%2Fb/executions", "/repositories/%ZZ"]) assert.equal(parseRoute(path), null);
});

test("newest execution uses start time regardless of state and has deterministic missing-time ordering", () => {
  const executions=[{execution_id:"old-running",state:"running",started_at:"2026-10-20T00:00:00Z"},{execution_id:"new",state:"completed",started_at:"2026-10-23T00:00:00Z"},{execution_id:"unknown",started_at:"invalid"}];
  assert.equal(newestExecution(executions).execution_id,"new");
  assert.equal(newestExecution([{execution_id:"b"},{execution_id:"a"}]).execution_id,"a");
  assert.equal(newestExecution([]),null);
});

test("load execution pages finds a newest execution beyond the first page", async () => {
  const pages={"0":{items:[{execution_id:"old",started_at:"2026-10-20T00:00:00Z"}],next_cursor:"1"},"1":{items:[{execution_id:"new",started_at:"2026-10-23T00:00:00Z"}],next_cursor:"2"},"2":{items:[],next_cursor:"2"}};
  const executions=await loadExecutionPages(cursor=>Promise.resolve(pages[cursor]));
  assert.equal(executions.length,2);assert.equal(newestExecution(executions).execution_id,"new");
});

test("pagination stops on a repeated cursor and cancellation propagates", async () => {
  const executions=await loadExecutionPages(async()=>({items:[{execution_id:"one"}],next_cursor:"0"}));
  assert.equal(executions.length,1);
  await assert.rejects(loadExecutionPages(async()=>{throw new DOMException("aborted","AbortError")}),{name:"AbortError"});
});
