// Minimal browser boundary for exercising the real application without a DOM dependency.
export class Element {
  constructor(tag="div") { this.tagName=tag.toUpperCase();this.classList={add:(name)=>{this.className=[this.className,name].filter(Boolean).join(" ");}};this.children=[];this.dataset={};this.attributes={};this.listeners={};this.value="";this.hidden=false;this.open=false;this.scrollTop=0;this.scrollHeight=1000;this.clientHeight=300;this.textContent=""; }
  append(...nodes) {for(const node of nodes)if(node?.tagName==="FRAGMENT")this.children.push(...node.children);else {node.parentNode?.removeChild(node);this.children.push(node);node.parentNode=this;}}
  replaceChildren(...nodes) {for(const child of this.children)child.parentNode=null;this.children=[];this.append(...nodes);if(this.tagName==="SELECT")this.value=this.children[0]?.value??"";}
  insertBefore(node, reference) {
    if(node.parentNode)node.parentNode.removeChild(node);
    const index=reference?this.children.indexOf(reference):this.children.length;
    this.children.splice(index,0,node);node.parentNode=this;
  }
  removeChild(node){this.children.splice(this.children.indexOf(node),1);node.parentNode=null;}
  remove(){this.parentNode?.removeChild(this);}
  get firstChild(){return this.children[0]??null;}
  get nextSibling(){if(!this.parentNode)return null;return this.parentNode.children[this.parentNode.children.indexOf(this)+1]??null;}
  get childNodes(){return this.children;}
  setAttribute(key,value){this.attributes[key]=value;}
  getAttribute(key){return this.attributes[key];}
  addEventListener(name,callback){this.listeners[name]=callback;}
  querySelectorAll(selector){const matches=[];for(const child of this.children){if(typeof child!=="object")continue;if(selector==="details[open]"&&child.tagName==="DETAILS"&&child.open)matches.push(child);if(selector==="[data-workflow-input]"&&child.dataset?.workflowInput)matches.push(child);matches.push(...(child.querySelectorAll?.(selector)??[]));}return matches;}
  get parentElement(){return this.parentNode??null;}
  getBoundingClientRect(){const top=this.parentNode?.dataset?.geometry ? this.parentNode.children.indexOf(this)*100-(this.parentNode.parentNode?.scrollTop??0) : 0;return {top,bottom:top+100};}
  showModal(){this.open=true;}
  close(){this.open=false;this.listeners.close?.();}
}
