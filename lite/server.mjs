// FastPick Lite, the hosted add-on: `npm run lite` (PORT sets the port; the host must give it a public https address).
import { DEFAULTS } from '../lib/config.mjs';
import { LiteApp } from './app.mjs';

const log = (o) => console.log(JSON.stringify({ at: new Date().toISOString(), ...o }));
const app = new LiteApp({ cfg: DEFAULTS, log });
app.listen(Number(process.env.PORT) || 7000).then((port) => console.log(`FastPick Lite on port ${port}`));
