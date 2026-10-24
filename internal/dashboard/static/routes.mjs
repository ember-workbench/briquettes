const REPOSITORIES_PATH = "/repositories";
const RUNS_SEGMENT = "runs";
const ID_PATTERN = /^[A-Za-z0-9_-]{1,80}$/;

export const repositoryPath = repositoryID => `${REPOSITORIES_PATH}/${encodeURIComponent(repositoryID)}/${RUNS_SEGMENT}`;
export const runPath = (repositoryID, jobID) => `${repositoryPath(repositoryID)}/${encodeURIComponent(jobID)}`;
export function parseRoute(pathname) {
  if (pathname === "/") return {repositoryID:"",jobID:""};
  const parts=pathname.split("/");
  if (parts.length<3 || parts.length>5 || parts[1]!==REPOSITORIES_PATH.slice(1) || !ID_PATTERN.test(parts[2])) return null;
  if (parts.length>3 && parts[3]!==RUNS_SEGMENT) return null;
  if (parts.length===5 && !ID_PATTERN.test(parts[4])) return null;
  return {repositoryID:parts[2],jobID:parts[4]??""};
}
export function newestJob(jobs) {
  return [...jobs].sort((a,b)=>(Date.parse(b.started_at)||0)-(Date.parse(a.started_at)||0)||a.id.localeCompare(b.id))[0]??null;
}
// The history cursor is a publication cursor, not a start-time ordering.
export async function loadRunPages(readPage) {
  const jobs=new Map(), seen=new Set();let cursor="0";
  while (!seen.has(cursor)) {
    seen.add(cursor);
    const page=await readPage(cursor);
    for (const job of page.items) jobs.set(job.id,job);
    if (!page.items.length || !page.next_cursor) break;
    cursor=page.next_cursor;
  }
  return [...jobs.values()];
}
