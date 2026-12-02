import './render-support.mjs';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {test} from 'node:test';
import ts from 'typescript';
import {React,tick} from './lib/hook-runtime.mjs';
import {deepMount,textOf} from './lib/deep-mount.mjs';
const src=await readFile(new URL('../src/components/op/business/business-answers.tsx',import.meta.url),'utf8');
const js=ts.transpileModule(src.replace(/^import .*$/gm,'').replace(/\bexport /g,''),{compilerOptions:{target:ts.ScriptTarget.ES2022,jsx:ts.JsxEmit.React}}).outputText;

test('EU with supplied codes and no list rule does not ask for the same codes again',()=>{
 const {verdict}=new Function(...['React','useEffect','useState'],js+';return {verdict};')(React,React.useEffect,React.useState);
 const c={jurisdiction:'eu',prediction:{reasoning:'Annex 22-01 has no rule for this good. Art. 60(2) UCC requires a judgement on the facts.'},triage:{route:'needs_info'},product:{hts:'8419.89',components:[{name:'Motor',hts:'8501.10'}]}};
 const v=verdict(c);
 assert.doesNotMatch(v.note,/Needs the tariff codes/);
 assert.match(v.note,/no product rule|broker/i);
});

test('EU missing codes keeps code guidance, while a listed-rule result keeps its answer',()=>{
 const {verdict}=new Function('React','useEffect','useState',js+';return {verdict};')(React,React.useEffect,React.useState);
 assert.match(verdict({jurisdiction:'eu',prediction:{reasoning:'HS codes required'},triage:{route:'needs_info'},product:{components:[]}}).note,/Needs the tariff codes/);
 assert.equal(verdict({jurisdiction:'eu',prediction:{origin_country:'Thailand'},triage:{route:'auto'},product:{hts:'8473',components:[{hts:'8471'}]}}).stamp,'THAILAND');
});

test('answers settle independently while failed-country guidance is visible immediately',async()=>{
 const pending=new Map();
 const cache=new Map();
 const context={React,useEffect:React.useEffect,useState:React.useState,useSearchParams:()=>new URLSearchParams('ids=a,b&failed=mx&busy=mx'),peek:k=>cache.get(k),put:(k,v)=>(cache.set(k,v),v),api:{getCase:id=>new Promise(resolve=>pending.set(id,resolve))},isSigninRequired:()=>false,marketName:c=>c==='mx'?'Mexico':c,BusinessBar:()=>null,Link:({children})=>children};
 const {BusinessAnswers}=new Function(...Object.keys(context),js+';return {BusinessAnswers};')(...Object.values(context));
 const app=deepMount(React.createElement(BusinessAnswers));
 try{
  app.refresh(); await tick();
  assert.match(app.all().map(e=>textOf(e)).join(' '),/Too many checks at once/);
  pending.get('b')({id:'b',jurisdiction:'ca',prediction:{origin_country:'Canada'},product:{name:'Test'},triage:{route:'auto'}});
  await tick();await app.flush();
  assert.match(app.all().map(e=>textOf(e)).join(' '),/CANADA/);
  assert.ok(app.find(e=>e.props?.['aria-busy']==='true').length,'first answer still loading');
 }finally{app.unmount();}
});
