# Demo parts lists with costs

Seven parts lists built from the pinned real CBP cases (`backend/internal/demos/fixtures`). Each one uploads in **Check a product → Have a parts list?** and carries money:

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

## Known gap: moves show no yearly saving yet

A parts list can only give a group's cost at the plant that makes it today. Once a file has any group costs, a move is priced only when the cost at **both** plants is known (`knownAddedCost`, `backend/internal/planner/compare.go`). So none of the 46 possible single-group moves in these files is priced, and no yearly saving is shown. The fix is tracked in the issue that links to this folder. Until then, add the destination plant's group cost in **Money inputs**.

Regenerate with `python3 docs/demo-files/generate.py` if the fixtures change.
