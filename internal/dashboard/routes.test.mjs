import test from "node:test";
import assert from "node:assert/strict";
import { repositoryPath, runPath, parseRoute, loadRunPages, newestJob } from "./static/routes.mjs";

test("repository and execution paths use stable IDs", () => {
  assert.equal(repositoryPath("homelab"), "/repositories/homelab/runs");
  assert.equal(runPath("homelab", "change-1"), "/repositories/homelab/runs/change-1");
  assert.deepEqual(parseRoute("/repositories/homelab"), {repositoryID:"homelab",jobID:""});
  assert.deepEqual(parseRoute("/repositories/homelab/runs/change-1"), {repositoryID:"homelab",jobID:"change-1"});
  for (const path of ["/api/jobs", "/repositories/a/metrics", "/repositories/a/runs/job/extra", "/repositories/a%2Fb/runs", "/repositories/%ZZ"]) assert.equal(parseRoute(path), null);
});

test("newest run uses start time regardless of state and has deterministic missing-time ordering", () => {
  const jobs=[{id:"old-running",state:"running",started_at:"2026-10-20T00:00:00Z"},{id:"new",state:"completed",started_at:"2026-10-23T00:00:00Z"},{id:"unknown",started_at:"invalid"}];
  assert.equal(newestJob(jobs).id,"new");
  assert.equal(newestJob([{id:"b"},{id:"a"}]).id,"a");
  assert.equal(newestJob([]),null);
});

test("load run pages finds a newest run beyond the first page", async () => {
  const pages={"0":{items:[{id:"old",started_at:"2026-10-20T00:00:00Z"}],next_cursor:"1"},"1":{items:[{id:"new",started_at:"2026-10-23T00:00:00Z"}],next_cursor:"2"},"2":{items:[],next_cursor:"2"}};
  const jobs=await loadRunPages(cursor=>Promise.resolve(pages[cursor]));
  assert.equal(jobs.length,2);assert.equal(newestJob(jobs).id,"new");
});

test("pagination stops on a repeated cursor and cancellation propagates", async () => {
  const jobs=await loadRunPages(async()=>({items:[{id:"one"}],next_cursor:"0"}));
  assert.equal(jobs.length,1);
  await assert.rejects(loadRunPages(async()=>{throw new DOMException("aborted","AbortError")}),{name:"AbortError"});
});
