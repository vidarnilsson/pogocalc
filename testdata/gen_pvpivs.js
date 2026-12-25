// Regenerates pvpivs_reference.json by running pvpivs.com's own calculate() in an
// empty sandbox (no network, no require). Download
// https://pvpivs.com/includes/calculate.js to a file of your own first, then run
// from the repo root:
//   node testdata/gen_pvpivs.js /path/to/calculate.js
// Base stats come from data/pokedex.json and are stored in the output, so the
// test does not depend on later stat corrections. Each league has the SHA-256 of
// the 4096 little-endian uint16 ranks (ordered atk, def, sta) and a few IV
// spreads with their rank, level and CP, which show readable failures.
const fs = require("fs"), vm = require("vm"), crypto = require("crypto");

const names = ["Medicham", "Azumarill", "Drapion", "Dragonite", "Gyarados", "Venusaur", "Mewtwo",
  "Garchomp", "Chansey", "Rayquaza", "Dragonair", "Swampert", "Registeel", "Pikachu", "Machamp",
  "Skarmory", "Giratina (Altered)", "Togekiss", "Lapras", "Bastiodon",
  "Shedinja", "Blissey", "Shuckle", "Magikarp"];
const caps = [1500, 2500, 0]; // Great, Ultra, Master; 0 is no limit
const spots = [[15, 15, 15], [0, 0, 0], [0, 15, 15], [15, 0, 0], [0, 12, 5], [0, 12, 4], [7, 13, 2], [3, 3, 14], [11, 11, 14]];

const sandbox = vm.createContext({ perfTiming: false, console: { log() {} } });
vm.runInContext(fs.readFileSync(process.argv[2], "utf8"), sandbox, { timeout: 10000 });
const dex = JSON.parse(fs.readFileSync(__dirname + "/../data/pokedex.json", "utf8"));

function ranks(s, cap) {
  // floor 0, levels 1 to 51
  const out = vm.runInContext(`calculate(${s.atk},${s.def},${s.sta},0,1,51,false,${cap},"")`, sandbox, { timeout: 60000 });
  const table = new Array(4096).fill(null);
  let rank = 0;
  for (const key of Object.keys(out)) {
    if (!/^\d/.test(key)) continue;
    for (const e of out[key]) table[e.IVs.A * 256 + e.IVs.D * 16 + e.IVs.S] = { rank: ++rank, level: e.L, cp: e.CP };
  }
  return table;
}

const result = {
  source: "pvpivs.com/includes/calculate.js, levels 1 to 51",
  species: names.map((name) => {
    const s = dex[name];
    if (!s) throw new Error("not in pokedex.json: " + name);
    return {
      name, atk: s.atk, def: s.def, sta: s.sta,
      leagues: caps.map((cap) => {
        const table = ranks(s, cap);
        const buf = Buffer.alloc(8192);
        table.forEach((r, i) => buf.writeUInt16LE(r ? r.rank : 0, 2 * i));
        return {
          cap,
          hash: crypto.createHash("sha256").update(buf).digest("hex"),
          spots: spots.map(([a, d, st]) => { const r = table[a * 256 + d * 16 + st]; return [a, d, st, r.rank, r.level, r.cp]; }),
        };
      }),
    };
  }),
};
fs.writeFileSync(__dirname + "/pvpivs_reference.json", JSON.stringify(result));
console.log(result.species.length, "species");
