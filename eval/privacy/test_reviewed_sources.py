#!/usr/bin/env python3
"""Owned small source wrappers; never network or operational configuration."""
import hashlib
import html
import importlib.util
import pathlib
import unittest
from unittest import mock

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('source_surface_admission',HERE/'live_admission.py')
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
URL='https://aistudio.google.com/docs/pricing'
RAW_URL='https://docs.litellm.ai/docs/providers/gemini'
HEADER='> ## AI Agent Context\n> - Full documentation index: https://aistudio.google.com/llms.txt\n'
CONTENT=HEADER+'\n# Synthetic pricing\nInput $2.00; output 65,536 tokens.\nLiteral &lt;marker&gt; stays encoded once.\n'

def digest(raw):return hashlib.sha256(raw).hexdigest()
def surface(url,raw):
 fn=getattr(m,'reviewed_source_surface',None)
 if fn:return fn(url,raw)
 value=digest(raw)
 if value!=m.REVIEWED_SOURCES.get(url):raise ValueError('existing raw-HTTP source hash refuses reviewed text')
 return {'sha256':value,'raw_sha256':value,'representation':'raw_http_bytes'}
def wrapper(content=CONTENT,nonce='fixture-a'):
 return ('<!doctype html><html><head><script nonce="'+nonce+'">var config="'+nonce+'";</script></head><body><noscript><pre>'+html.escape(content)+'</pre></noscript><noscript><iframe src="about:blank"></iframe></noscript></body></html>').encode()

class ReviewedSourceTests(unittest.TestCase):
 def checked(self,raw,content=CONTENT,url=URL):
  with mock.patch.dict(m.REVIEWED_SOURCES,{url:digest(content.encode())}):return surface(url,raw)
 def test_dynamic_envelope_does_not_change_reviewed_content_hash(self):
  first,second=wrapper(nonce='fixture-a'),wrapper(nonce='fixture-b')
  a,b=self.checked(first),self.checked(second)
  self.assertEqual(a['sha256'],digest(CONTENT.encode()));self.assertEqual(a['sha256'],b['sha256'])
  self.assertNotEqual(a['raw_sha256'],b['raw_sha256'])
  self.assertEqual(a['representation'],'aistudio_noscript_pre_html_unescape_once_utf8')
 def test_any_decoded_price_limit_or_whitespace_change_refuses(self):
  for changed in [CONTENT.replace('$2.00','$4.00'),CONTENT.replace('65,536','1,048,576'),CONTENT+'\n',CONTENT.replace('Synthetic','Different')]:
   with self.subTest(change=digest(changed.encode())),self.assertRaises(ValueError):self.checked(wrapper(changed))
 def test_entities_are_decoded_exactly_once_not_by_both_parser_and_helper(self):
  result=self.checked(wrapper())
  self.assertEqual(result['sha256'],digest(CONTENT.encode()))
  with self.assertRaises(ValueError):self.checked(wrapper(),html.unescape(CONTENT))
 def test_absent_duplicate_nested_or_malformed_designated_blocks_refuse(self):
  encoded=html.escape(CONTENT)
  invalid=[
   '<html>no designated documentation</html>',
   ('<noscript><pre>'+encoded+'</pre></noscript>')*2,
   '<noscript><pre>'+encoded+'</pre></noscript><noscript><pre>different block</pre></noscript>',
   '<noscript><pre>'+encoded+'<pre>nested</pre></pre></noscript>',
   '<noscript><noscript><pre>'+encoded+'</pre></noscript></noscript>',
   '<noscript><div><pre>'+encoded+'</pre></div></noscript>',
   '<noscript><pre>'+encoded+'</noscript>',
   '<noscript><pre>'+encoded+'</pre>',
   '<noscript><pre>'+encoded+'</pre malformed></noscript>',
   '<noscript><pre data-extra="unsupported">'+encoded+'</pre></noscript>',
   '<noscript/><pre>'+encoded+'</pre>',
   '<noscript><pre>'+encoded+'<!--markup--></pre></noscript>',
   '<noscript><pre>'+encoded+'</pre>unexpected text</noscript>',
   '<noscript><pre>'+encoded+'</pre></noscript',
  ]
  for raw in invalid:
   with self.subTest(case=digest(raw.encode())),self.assertRaises(ValueError):self.checked(raw.encode())
 def test_documentation_text_inside_script_comment_or_inert_markup_is_not_a_block(self):
  fake='<noscript><pre>'+html.escape(CONTENT)+'</pre></noscript>'
  for raw in ['<script>const fixture=`'+fake+'`;</script>','<!--'+fake+'-->','<template>'+fake+'</template>','<textarea>'+fake+'</textarea>']:
   with self.subTest(case=digest(raw.encode())),self.assertRaises(ValueError):self.checked(raw.encode())
  real=wrapper().decode().replace('<head>','<head><script>const fixture=`'+fake+'`;</script>')
  self.assertEqual(self.checked(real.encode())['sha256'],digest(CONTENT.encode()))
 def test_unknown_url_invalid_utf8_empty_oversized_and_wrong_header_refuse(self):
  for url,raw in [(URL,b''),(URL,b'\xff'),(URL,b'x'*(4*1024*1024+1)),('https://aistudio.google.com/docs/unreviewed',wrapper()),('https://unknown.example.invalid/docs/pricing',wrapper())]:
   with self.subTest(url=url,size=len(raw)),self.assertRaises(ValueError):self.checked(raw,url=url)
  wrong='unmarked synthetic content'
  with self.assertRaises(ValueError):self.checked(wrapper(wrong),wrong)
 def test_allowlist_and_size_bounds_apply_even_when_raw_bytes_match_a_pin(self):
  raw=CONTENT.encode()
  with mock.patch.dict(m.REVIEWED_SOURCES,{'https://aistudio.google.com/docs/unreviewed':digest(raw)}):
   with self.assertRaises(ValueError):surface('https://aistudio.google.com/docs/unreviewed',raw)
  huge=b'x'*(4*1024*1024+1)
  with mock.patch.dict(m.REVIEWED_SOURCES,{RAW_URL:digest(huge)}):
   with self.assertRaises(ValueError):surface(RAW_URL,huge)
 def test_litellm_retains_exact_raw_bytes_and_no_wrapper_parser(self):
  raw=b'<html><body>synthetic raw provider documentation &amp; preserved</body></html>'
  with mock.patch.dict(m.REVIEWED_SOURCES,{RAW_URL:digest(raw)}):
   result=surface(RAW_URL,raw)
   self.assertEqual(result['sha256'],digest(raw));self.assertEqual(result['raw_sha256'],digest(raw))
   self.assertEqual(result['representation'],'raw_http_bytes')
   with self.assertRaises(ValueError):surface(RAW_URL,raw+b'\n')

if __name__=='__main__':unittest.main()
