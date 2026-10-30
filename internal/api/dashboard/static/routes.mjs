const REPOSITORIES_PATH = "/repositories";
const EXECUTIONS_SEGMENT = "executions";
const ID_PATTERN = /^[A-Za-z0-9_-]{1,80}$/;

export const repositoryPath = repositoryID => `${REPOSITORIES_PATH}/${encodeURIComponent(repositoryID)}/${EXECUTIONS_SEGMENT}`;
export const executionPath = (repositoryID, executionID) => `${repositoryPath(repositoryID)}/${encodeURIComponent(executionID)}`;
export function parseRoute(pathname) {
  if (pathname === "/") return {repositoryID:"",executionID:""};
  const parts=pathname.split("/");
  if (parts.length<3 || parts.length>5 || parts[1]!==REPOSITORIES_PATH.slice(1) || !ID_PATTERN.test(parts[2])) return null;
  if (parts.length>3 && parts[3]!==EXECUTIONS_SEGMENT) return null;
  if (parts.length===5 && !ID_PATTERN.test(parts[4])) return null;
  return {repositoryID:parts[2],executionID:parts[4]??""};
}
export function newestExecution(executions) {
  return [...executions].sort((a,b)=>(Date.parse(b.started_at)||0)-(Date.parse(a.started_at)||0)||a.execution_id.localeCompare(b.execution_id))[0]??null;
}
// The detail cursor is a publication cursor, not a start-time ordering.
export async function loadExecutionPages(readPage) {
  const executions=new Map(), seen=new Set();let cursor="0";
  while (!seen.has(cursor)) {
    seen.add(cursor);
    const page=await readPage(cursor);
    for (const execution of page.items) executions.set(execution.execution_id,execution);
    if (!page.items.length || !page.next_cursor) break;
    cursor=page.next_cursor;
  }
  return [...executions.values()];
}
