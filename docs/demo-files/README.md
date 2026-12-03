# Demo parts lists with costs

Ten parts lists built from the pinned real CBP cases (`backend/internal/demos/fixtures`). Each one uploads in **Check a product → Have a parts list?** and carries money:

- **Annual units** and **Unit price (USD)** on the first row, so imports a year = units × price.
- **Unit cost (USD)** on every part and on the first operation of final assembly, so each group gets a yearly cost at its plant.
- **HTS code** for the product.
- The plants from the CBP case, plus one **extra plant in a third country** (a `plant` row: it makes nothing today but could), so moves can be compared across countries.

The parts, countries, plants, groups and operations are from the ruling. **The costs, volumes, prices and the extra plant are illustrative**, not from the ruling.

| File | CBP ruling | CBP held | Countries | Imports a year |
|---|---|---|---|---|
| `01-heat-gun-n328954.csv` | N328954 | China | Thailand, China, + Vietnam | $1,440,000 (60,000 × $24.00) |
| `02-gas-grill-n335085.csv` | N335085 | China | China, Indonesia, + Vietnam | $7,560,000 (40,000 × $189.00) |
| `03-power-bank-n352355.csv` | N352355 | China | Vietnam, China, + Malaysia | $2,375,000 (250,000 × $9.50) |
| `04-lidar-n359371.csv` | N359371 | Thailand | Thailand, Vietnam, China, + Malaysia | $10,400,000 (20,000 × $520.00) |
| `05-gas-heater-n345976.csv` | N345976 | China | China, Vietnam, + Thailand | $4,515,000 (35,000 × $129.00) |
| `06-led-tub-light-n350085.csv` | N350085 | China | China, Thailand, + Vietnam | $2,100,000 (150,000 × $14.00) |
| `07-speed-sensor-n350727.csv` | N350727 | China | China, Thailand, + Mexico | $2,040,000 (300,000 × $6.80) |
| `08-paper-napkins-n341898.csv` | N341898 | Indonesia | Indonesia, China, + Vietnam | $2,400,000 (2,000,000 × $1.20) |
| `09-dryer-latch-moulded-n351460.csv` | N351460 (scenario 1) | Thailand | China, Thailand, + Malaysia | $550,000 (500,000 × $1.10) |
| `10-plush-dinosaur-n343777.csv` | N343777 (scenario 1) | China | China, Vietnam, + Bangladesh | $1,000,000 (80,000 × $12.50) |

N351460 gives facts, not a parts list, so file 09 lists the parts and steps those facts name (Chinese resin and spring; moulding and assembly in Thailand).

## Demo files for 4 Dec

Upload these in **Check a product** (#1213, #1216). Expected origin is what CBP held. 95% or more is confirmed only where a live run says so.

| File | Ruling | Expected origin | Evidence |
|---|---|---|---|
| `06-led-tub-light-n350085.csv` | N350085 | China | Live 2 Dec, owner's tub light file: China 99% |
| `08-paper-napkins-n341898.csv` | N341898 | Indonesia | Live 2 Dec, owner's napkins file: Indonesia 99%; dev run 22 Nov 0.95 |
| `09-dryer-latch-moulded-n351460.csv` | N351460 | Thailand | Live 2 Dec, owner's PDF: Thailand 99%; seeded case 0.96–0.98 |
| `07-speed-sensor-n350727.csv` | N350727 | China | Dev run 21 Nov from CBP facts: China 0.98 |
| `10-plush-dinosaur-n343777.csv` | N343777 | China | Dev run 22 Nov from CBP facts: China 0.98 |
| `03-power-bank-n352355.csv` | N352355 | China | Dev run 21 Nov from CBP facts: China 0.95 |

The dev runs read CBP's full description, not a parts list. Every file in this table needs a live upload on undelabs.dev before it goes on stage; until then, upload only 06, 08 and 09.

Do not use on stage: PCR analyzer (#1209), integrated circuit (#1210), dryer latch assembled (78% from a file).

## How moves are priced

A parts list can only give a group's cost at the plant that makes it today. Since #1319, a move is still priced on duty when the destination plant's cost is missing: the yearly saving shows, and a note names the moved groups whose extra cost at the new plant is not counted (`costs_not_given`). For a full net, add the destination plant's group cost in **Money inputs**.

Regenerate with `python3 docs/demo-files/generate.py` if the fixtures change.
