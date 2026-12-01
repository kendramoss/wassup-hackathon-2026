#!/usr/bin/env python3
"""Reviewed-shape quality profile and finite composed model-call ceilings."""
import copy

_MODELS={'engine':'gemini-4-argon','fallback':'gemini-3.8-flash','verifier':'gemini-4-argon',
         'agent':'gemini-3.8-flash','extract':'gemini-4-argon','router':'gemini-3.8-flash','near_miss':'gemini-4-argon'}
_QUALITY={'engine_output_tokens':8000,'japan_output_tokens':8192,'verifier_output_tokens':6000,
          'agent_output_tokens':2000,'extract_output_tokens':6000,'near_miss_output_tokens':1500,
          'mapper_output_tokens':300,'precedent_k':5,'engine_attempts':1,'fallback_attempts':1,
          'shared_retries':3,'verifier_tool_calls':6,'agent_tool_calls':6,'terminal_turn_allowance':3,
          'verifier_votes':1,'verifier_prompt':'v2','verifier_panel':True,'verifier_panel_low':.89,
          'verifier_panel_high':.95,'planner_max_moves':12,'planner_concurrency':8,'plan_confidence':.92,
          'near_miss_advice':True,'near_miss_max':2,'near_miss_floor':.85,'follow_advice':True,
          'max_in_flight':4,'primary_timeout_seconds':30,'fallback_timeout_seconds':60,
          'call_gap_seconds':8,'cool_down_seconds':60,'privacy_lease_seconds':1800}
_STRINGS={'profile_id':'product-quality-gateway-study-v1',
          'retrieval':'same_frozen_dated_public_corpus_and_local_verifier_search_in_all_modes',
          'routing':'known_frozen_general_or_specialist_stratum_not_router_accuracy',
          'request_contract':'single_nonstreaming_http_request_no_redirect_replay_proxy_or_adapter_continuation',
          'gateway_internal_multiplication':'not_attested_normal_documented_contract_only_known_violation_halts_programme',
          'reservation_policy':'documented_absolute_billing_bounds_separate_from_unchanged_quality_caps',
          'execution_policy':'rolling-raw-reservation-complete-run-v1',
          'evidence_status':'unexecuted_unreviewed_live_profile_no_inference_authority'}


def validate_profile(profile):
    if not isinstance(profile,dict) or set(profile)!=set(_STRINGS)|{'schema_version','models','quality'} or type(profile['schema_version']) is not int or profile['schema_version']!=1:
        raise ValueError('closed frozen study profile required')
    if profile['models']!=_MODELS or any(profile[k]!=v for k,v in _STRINGS.items()):
        raise ValueError('unapproved alias or execution policy')
    quality=profile['quality']
    if not isinstance(quality,dict) or set(quality)!=set(_QUALITY) or any(type(quality[k]) is not type(v) or quality[k]!=v for k,v in _QUALITY.items()):
        raise ValueError('quality profile differs from frozen source settings')
    return copy.deepcopy(profile)


def raw_call_bounds(profile):
    p=validate_profile(profile);q=p['quality']
    shared=q['shared_retries']+1
    engine=q['engine_attempts']+q['fallback_attempts']
    views=3 if q['verifier_panel'] else 1
    verifier=(q['verifier_tool_calls']+q['terminal_turn_allowance'])*shared*views*q['verifier_votes']
    advice=q['near_miss_max']*shared*(1+int(q['follow_advice'])) if q['near_miss_advice'] else 0
    plan=engine+(q['planner_max_moves']+int(q['follow_advice']))*(engine+verifier)+advice
    agent=(q['agent_tool_calls']+q['terminal_turn_allowance'])*shared+q['agent_tool_calls']*(engine+2*shared)
    bounds={'general':engine,'japan':engine,'pharma':engine,'textile':engine,'part102':engine,
            'verifier_task':verifier,'planner_search':plan,'chat_agent':agent,
            'planner':engine+plan,'chat':engine+agent,'mcp-source':engine+plan+agent,'media':shared+engine}
    supplement=12*9*engine+9*bounds['planner']+9*bounds['chat']+9*bounds['mcp-source']+3*9*bounds['media']
    bounds['whole_plan_raw_attempts']=(540+2160)*engine+supplement
    bounds['supplemental_raw_attempts']=supplement
    return bounds
