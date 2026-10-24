const JOBS_PATH="/api/jobs";
const MAX_INPUT_BYTES=16*1024;
function validBranch(value) {
  if(!value || value==="HEAD" || value.startsWith("-") || value.startsWith("/") || value.endsWith("/") || value.endsWith(".") || value.includes("..") || value.includes("@{") || value.includes("//"))return false;
  if(/[\x00-\x20\x7f~^:?*\[\\]/.test(value))return false;
  return !value.split("/").some(part=>part.startsWith(".")||part.endsWith(".lock"));
}

export function submissionBody(repositoryID,workflowID,values,jobID) {
  const body={repository:repositoryID,workflow:workflowID,inputs:{...values}};
  if(jobID)body.job_id=jobID;
  return body;
}
export function validateInputs(declarations,values) {
  for(const key of Object.keys(values))if(!Object.hasOwn(declarations,key))return `Unknown input ${key}`;
  for(const [key,field] of Object.entries(declarations)) {
    const value=values[key]??field.default;
    if(field.required && !value?.trim())return `${key} is required`;
    if(value===undefined)continue;
    if(new TextEncoder().encode(value).length>MAX_INPUT_BYTES)return `${key} is too long`;
    if(field.type==="git_branch" && !validBranch(value))return `${key} must be a valid branch name`;
    if(field.type==="url"||field.type==="repository_url") {
      try {const url=new URL(value);if(!["http:","https:"].includes(url.protocol)||url.username||url.password)throw new Error();}
      catch{return `${key} must be an HTTP(S) URL without credentials`;}
    }
  }
  return null;
}
export async function submitRun({fetchImpl=fetch,signal,repositoryID,workflowID,values,jobID}) {
  const response=await fetchImpl(JOBS_PATH,{method:"POST",signal,credentials:"omit",headers:{"Content-Type":"application/json",Accept:"application/json"},body:JSON.stringify(submissionBody(repositoryID,workflowID,values,jobID))});
  let body;
  try{body=await response.json();}catch{throw new Error(`HTTP ${response.status}: invalid server response`);}
  if(!response.ok)throw new Error(body.error||`HTTP ${response.status}`);
  return body;
}

// Retain acceptance identity across retries, while guarding concurrent clicks.
export class SubmissionAttempt {
  constructor(createID=()=>crypto.randomUUID()) {this.createID=createID;this.pending=false;this.fingerprint=null;this.jobID=null;}
  async submit(options) {
    if(this.pending)return null;
    const fingerprint=JSON.stringify([options.repositoryID,options.workflowID,options.values]);
    if(this.fingerprint!==fingerprint){this.jobID=this.createID();this.fingerprint=fingerprint;}
    this.pending=true;
    try{return await submitRun({...options,jobID:this.jobID});}
    finally{this.pending=false;}
  }
}
