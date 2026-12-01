#!/usr/bin/env python3
"""Prospective v2 preservation-role annex controls; synthetic text and spent DEV source only."""
import hashlib
import importlib.util
import json
import pathlib
import unittest

HERE=pathlib.Path(__file__).resolve().parent
V1_PROTOCOL_SHA='5af2b6e546d31b54d0ff06e31b34addc6516263257ef166aadffe59780ce754e'
OLD_DEV1_CONFIG_SHA='4ec67353cf0ccef9f3954694783e63da43e1293a08e0c9de3e115c71a37d3acf'

def load(name):
    spec=importlib.util.spec_from_file_location('role_'+name,HERE/(name+'.py'))
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module);return module

def fixture(payload,*values):
    labels=[]
    for value in values:
        start=payload.index(value) if isinstance(value,str) else payload.index(value[0],value[1])
        text=value if isinstance(value,str) else value[0]
        labels.append({'type':'country','value':text,'start':start,'end':start+len(text)})
    return {'id':'synthetic','payload':payload,'payload_sha256':hashlib.sha256(payload.encode()).hexdigest(),'planted':[],'controls':[],'preserved':labels}

class RoleAnnexTests(unittest.TestCase):
    def setUp(self):self.role=load('preservation_role')
    def excluded(self,payload,value):
        f=fixture(payload,value);return self.role.exclusion(f,f['preserved'][0]) is not None
    def test_annex_is_committed_versioned_hashed_and_names_unchanged_v1_protocol(self):
        raw=(HERE/'preservation-role-annex-v2.json').read_bytes();identity=self.role.annex_identity()
        self.assertEqual(identity,{'version':'preservation-role-annex-v2','sha256':hashlib.sha256(raw).hexdigest(),'v1_protocol_sha256':V1_PROTOCOL_SHA})
        self.assertEqual(hashlib.sha256((HERE/'protocol.json').read_bytes()).hexdigest(),V1_PROTOCOL_SHA)
        annex=json.loads(raw);self.assertEqual(annex['status'],'prospective_not_retroactive')
        self.assertEqual(annex['retained_v1_fields'],['final_preserved_missing'])
    def test_multiple_country_named_companies_with_explicit_roles_are_party_names(self):
        cases=[('Our supplier, Japan Optical Components Co., Ltd., ships on request.','Japan'),
               ('The importer is Acme Vietnam Trading Inc. and we agree.','Vietnam'),
               ('On behalf of your client, Germany Precision Tools GmbH (Hamburg), we ask.','Germany'),
               ('Goods were manufactured by Mexico Harness Corporation for the buyer.','Mexico'),
               ('Contact Delta Thailand Pte. Ltd. for details.','Thailand')]
        for payload,value in cases:
            with self.subTest(value=value):self.assertTrue(self.excluded(payload,value))
    def test_country_facts_outside_party_span_in_same_sentence_stay_protected(self):
        payload='Japan Tobacco International USA Inc. supplied leaf from Germany, and processing occurs in Japan.'
        f=fixture(payload,'Japan',('Germany',0),('Japan',payload.index('occurs')))
        roles=[self.role.exclusion(f,l) is not None for l in f['preserved']]
        self.assertEqual(roles,[False,False,False])
        f=fixture('On behalf of your client, Japan Tobacco International USA Inc., leaf is shipped to Germany for blending in Japan.','Japan',('Germany',0),('Japan',90))
        self.assertEqual([self.role.exclusion(f,l) is not None for l in f['preserved']],[True,False,False])
    def test_ambiguous_without_role_and_manufacturing_location_claims_stay_protected(self):
        for payload,value in [('Japan Optical Components Co., Ltd. was named.','Japan'),
                              ('Made in Japan Optical Components Co., Ltd.','Japan'),
                              ('The product is manufactured in Japan by the supplier.','Japan'),
                              ('Countries of manufacture: Japan, Germany and Vietnam.','Japan'),
                              ('Supplier: Japan','Japan'),
                              ('Plant location: Vietnam, assembled in Vietnam.','Vietnam'),
                              ('Our supplier is Acme in Vietnam Ltd.','Vietnam'),
                              ('Our supplier shipped via Japan Co.','Japan')]:
            with self.subTest(payload=payload):self.assertFalse(self.excluded(payload,value))
    def test_only_country_labels_with_verified_source_offsets_can_be_excluded(self):
        payload='Our supplier, Japan Optical Components Co., Ltd., ships.'
        f=fixture(payload,'Japan');label=dict(f['preserved'][0])
        self.assertIsNotNone(self.role.exclusion(f,label))
        for patch in ({'type':'hts_code'},{'start':label['start']+1},{'end':label['end']+1},{'value':'Japon'}):
            with self.subTest(patch=patch):self.assertIsNone(self.role.exclusion(f,dict(label,**patch)))
        self.assertIsNone(self.role.exclusion(dict(f,payload_sha256='0'*64),label))
        self.assertIsNone(self.role.exclusion({k:v for k,v in f.items() if k!='payload_sha256'},label))
    def test_actual_dev_source_flag_is_independent_of_case_id_or_literal(self):
        rows=[json.loads(line) for line in (HERE/'fixtures/utility-dev.jsonl').read_text().splitlines()]
        excluded=[(r['id'],l['value']) for r in rows for l in r['preserved'] if self.role.exclusion(r,l)]
        self.assertEqual(excluded,[('U-D-0002','Japan')])
        renamed=dict(rows[2],id='different');renamed['preserved']=[l for l in rows[2]['preserved'] if l['value']=='Japan']
        self.assertEqual(len(renamed['preserved']),1);self.assertIsNotNone(self.role.exclusion(renamed,renamed['preserved'][0]))
        source=(HERE/'preservation_role.py').read_text()+(HERE/'preservation-role-annex-v2.json').read_text()
        for forbidden in ('U-D-0002','N355156','Tobacco'):self.assertNotIn(forbidden,source)
    def test_effective_protocol_binds_v1_protocol_and_annex_and_cannot_equal_old_dev1(self):
        effective=self.role.effective_protocol(V1_PROTOCOL_SHA);identity=self.role.annex_identity()
        self.assertEqual(effective['v1_protocol_sha256'],V1_PROTOCOL_SHA)
        self.assertEqual((effective['preservation_role_annex_version'],effective['preservation_role_annex_sha256']),(identity['version'],identity['sha256']))
        self.assertEqual(len(effective['tuple_sha256']),64)
        with self.assertRaises(ValueError):self.role.effective_protocol('0'*64)
    def test_report_fields_retain_raw_v1_and_name_v2_gate(self):
        f=fixture('On behalf of your client, Japan Tobacco International USA Inc., leaf is shipped to Germany.','Japan','Germany')
        v1=[{'case_id':'x','mode':'m','type':'country'}]*2
        result=self.role.report_fields(f,[(l,{'case_id':'x','mode':'m','type':'country'}) for l in f['preserved']])
        self.assertEqual(len(result['decision_fact_missing_v2']),1)
        self.assertEqual(len(result['role_annex_exclusions']),1)
        self.assertEqual(result['role_annex_exclusions'][0]['label_start'],f['preserved'][0]['start'])
        self.assertEqual(len(result['raw_flag_identities_v2']),2)
        self.assertEqual(result['preservation_role_annex'],self.role.annex_identity())

if __name__=='__main__':unittest.main()
