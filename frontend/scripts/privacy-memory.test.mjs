import assert from "node:assert/strict";
import { test } from "node:test";
import { recallCase, rememberCase } from "../src/lib/privacy-memory.ts";
test("temporary case overlays stay in memory and are bounded",()=>{globalThis.sessionStorage={setItem(){throw Error("raw browser persistence")},getItem(){throw Error("raw browser persistence")}};rememberCase("private",{question:"Contact: fictitious person"});assert.equal(recallCase("private").question,"Contact: fictitious person");for(let i=0;i<40;i++)rememberCase("case-"+i,{id:i});assert.equal(recallCase("private"),undefined);assert.equal(recallCase("case-39").id,39);delete globalThis.sessionStorage;});
