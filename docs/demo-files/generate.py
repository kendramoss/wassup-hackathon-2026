"""Builds the demo parts lists in this folder from the pinned real CBP cases.
Costs, volumes, prices and the extra plant per file are illustrative. Run: python3 docs/demo-files/generate.py"""
import json, csv, sys, os
HERE = os.path.dirname(os.path.abspath(__file__))
FIX = os.path.join(HERE, "..", "..", "backend", "internal", "demos", "fixtures")
OUT = HERE
# N351460 scenario 1 gives facts only; this is the parts list those facts describe.
DRYER_LATCH = {"plants": [
    {"id": "cn", "name": "China", "country": "China", "capabilities": ["resin_compounding"]},
    {"id": "th", "name": "Thailand moulding plant", "country": "Thailand", "capabilities": ["component_moulding", "final_assembly"]}],
  "components": [
    {"name": "PA66 plastic resin pellets", "made_in": "China", "plant": "cn", "group": "resin_compounding", "qty": 1},
    {"name": "metal spring", "made_in": "China", "plant": "cn", "group": "bought_in", "qty": 1}],
  "operations": [
    {"name": "dehumidify the resin and injection-mould the housing and lever", "plant": "th", "group": "component_moulding"},
    {"name": "hand-attach the spring to the lever and housing and press the three parts together", "plant": "th", "group": "final_assembly"}]}
def product(f):
    d = json.load(open(f"{FIX}/{f}.json"))
    if f == "dryer_latch_moulded": return d, DRYER_LATCH
    def find(o):
        if isinstance(o, dict):
            if "components" in o and "plants" in o: return o
            for v in o.values():
                r = find(v)
                if r: return r
        if isinstance(o, list):
            for v in o:
                r = find(v)
                if r: return r
    return d, find(d)
# file, slug, annual units, unit price, hts, extra plant (name, country, caps), unit costs by component name (USD per finished unit), op costs by group
SPEC = [
 ("heatgun_2022","01-heat-gun-n328954",60000,24.00,"8419.89.95",("Binh Duong plant","Vietnam",["motor_fan_assembly","pcba","switch_cord_minor_parts","cord_knobs_covers","final_assembly"]),
   {"main housing":1.10,"front cover":0.35,"heating element":1.40,"electric motor":2.60,"fan":0.30,"motor support":0.20,"printed circuit board assembly (PCBA)":1.90,"switch":0.45,"power cord":0.70,"wiring":0.08,"knob":0.10,"back cover":0.30,"support ring, heat insulator and fasteners":0.25},{"final_assembly":1.60}),
 ("gas_grill_2023","02-gas-grill-n335085",40000,189.00,"7321.11.10",("Dong Nai plant","Vietnam",["burners_and_gas_train","cooking_surface_frame","final_assembly"]),
   {"Deep draw main lids":9.50,"Formed and punched fireboxes":8.00,"Lid handle, badges, and thermometer":3.20,"Manifold tube, regulator hose, fittings, and gas valves":6.40,"Manifold sub-assemblies":2.10,"LP regulator sub-assembly":3.30,"Perforated tube steel, fuel mixer screw, spider mesh, and burner cap":2.20,"Burners":4.10,"Knobs":0.90,"Control panels":4.60,"Cart frames":11.00,"Side shelves":5.20,"Cooking area":7.80,"Screws, bolts, and nuts":1.10},{"final_assembly":9.00}),
 ("power_bank_2025","03-power-bank-n352355",250000,9.50,"8507.60.00",("Penang plant","Malaysia",["pcba_manufacturing","power_charging_modules","housing_cables_parts","final_assembly"]),
   {"Printed circuit board assembly (with a USB-A and a micro-USB connector)":0.85,"Light guide":0.04,"Light shield":0.03,"Plastic button":0.02,"Injection molded case (bottom and top cases)":0.38,"Two cylindrical lithium-ion battery cells":1.70,"Charging cable":0.22},{"final_assembly":0.45}),
 ("lidar_s1","04-lidar-n359371",20000,520.00,"9015.80.20",("Penang EMS plant","Malaysia",["main_boards","rx_tx_boards","final_assembly"]),
   {"Top Main Board (TMB) PCBA":38.00,"Bottom Main Board (BMB) PCBA":31.00,"receiver (RX) PCBA":46.00,"transmitter (TX) PCBA":52.00,"lenses, laser emitters and detectors, flexible printed circuits, brackets, heat sink, motor, covers, base and all other components":118.00},{"final_assembly":24.00}),
 ("gas_heater_2025","05-gas-heater-n345976",35000,129.00,"7321.81.50",("Chonburi plant","Thailand",["heating_cooling_core","chassis_metal_parts","valves_regulators_tubes","final_assembly"]),
   {"burner assembly":7.80,"oxygen depletion sensor assemblies and ignitor module":6.20,"front and back panel assemblies and wall bracket":9.40,"thermostatic gas valve and aluminium tubes":8.60,"gas selector valve and regulators":3.90},{"final_assembly":7.50}),
 ("tublight_2025","06-led-tub-light-n350085",150000,14.00,"9405.11.40",("Bac Ninh plant","Vietnam",["led_pcba","lens","base_harness_seals","final_assembly"]),
   {"LED printed circuit board assembly (PCBA), populated with a South Korean LED":1.60,"lens":0.55,"lamp base":0.70,"wiring harness":0.45,"PVC sealing and O-ring":0.12},{"final_assembly":0.90}),
 ("paper_napkins_2024","08-paper-napkins-n341898",2000000,1.20,"4818.30.00",("Ho Chi Minh City converting plant","Vietnam",["surface_printing_decor","final_assembly"]),
   {"parent rolls of tissue paper":0.42},{"final_assembly":0.18}),
 ("dryer_latch_moulded","09-dryer-latch-moulded-n351460",500000,1.10,"3926.90.99",("Penang moulding plant","Malaysia",["component_moulding","final_assembly"]),
   {"PA66 plastic resin pellets":0.12,"metal spring":0.05},{"component_moulding":0.20,"final_assembly":0.08}),
 ("plush_dinosaur_2024","10-plush-dinosaur-n343777",80000,12.50,"9503.00.00",("Dhaka sewing plant","Bangladesh",["plush_shell_cut_sew","final_assembly"]),
   {"sewn and embroidered plush body shell and dorsal fin":2.40,"polyester fibre fill and pellet bag":0.60},{"final_assembly":0.70}),
 ("speed_sensor_2025","07-speed-sensor-n350727",300000,6.80,"9031.80.80",("Monterrey plant","Mexico",["pcba_manufacturing","housing_and_cables","final_assembly"]),
   {"Printed circuit board assembly (PCBA) with Hall Effect sensor":1.35,"Wire harness":0.42,"Specialized electrical connector":0.30,"Plastic housing":0.25},{"final_assembly":0.55}),
]
HDR = ["Name","Country","Plant","Group","Type","Plant capabilities","Qty","Unit cost (USD)","Annual units","Unit price (USD)","HTS code"]
for f, slug, units, price, hts, extra, costs, opcost in SPEC:
    d, p = product(f)
    plants = {pl["id"]: pl for pl in p["plants"]}
    capsdone = set()
    rows = []
    def caps(pid):
        if pid in capsdone or pid not in plants: return ""
        capsdone.add(pid); return "; ".join(plants[pid].get("capabilities") or [])
    def pname(pid, country):
        if pid not in plants: return country
        n = plants[pid]["name"]
        return plants[pid]["country"] if n.lower().endswith(" suppliers") else n
    for c in p["components"]:
        pid = c.get("plant") or ""
        rows.append([c["name"], c["made_in"], pname(pid, c["made_in"]), ("" if c.get("group")=="bought_in" else c.get("group","")), "component", caps(pid), c.get("qty") or 1, f'{costs[c["name"]]:.2f}', "", "", ""])
    costed = set()
    for o in p.get("operations", []):
        pid = o.get("plant"); g = o.get("group","")
        cost = ""
        if g in opcost and g not in costed:
            cost = f"{opcost[g]:.2f}"; costed.add(g)
        rows.append([o.get("name") or o.get("description"), plants[pid]["country"], pname(pid,""), g, "operation", caps(pid), "", cost, "", "", ""])
    for pid, pl in plants.items():
        if pid not in capsdone:
            rows.append([pname(pid, pl["country"]), pl["country"], pname(pid, pl["country"]), "", "plant", caps(pid), "", "", "", "", ""])
    rows.append([extra[0], extra[1], extra[0], "", "plant", "; ".join(extra[2]), "", "", "", "", ""])
    rows[0][8], rows[0][9], rows[0][10] = str(units), f"{price:.2f}", hts
    with open(f"{OUT}/{slug}.csv", "w", newline="") as fh:
        w = csv.writer(fh); w.writerow(HDR); w.writerows(rows)
    print(slug, len(rows), "rows; CBP held", d.get("cbp_held"))
