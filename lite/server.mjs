// FastPick Lite, the hosted add-on: `npm run lite`. PORT sets the port (default 7000); HOST=127.0.0.1 keeps it to
// this PC (to try it locally). Online, the host must give it a public https address.
import { DEFAULTS } from '../lib/config.mjs';
import { LiteApp } from './app.mjs';

const log = (o) => console.log(JSON.stringify({ at: new Date().toISOString(), ...o }));
const app = new LiteApp({ cfg: DEFAULTS, log });
app.listen(Number(process.env.PORT) || 7000, process.env.HOST || undefined).then((port) => console.log(`FastPick Lite on port ${port}`));
