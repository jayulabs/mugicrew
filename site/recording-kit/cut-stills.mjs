#!/usr/bin/env node
// Cuts the tutorial's session stills from the committed capture (capture/<session>/NNNN.ansi),
// as stills.json names them. Costs no plan usage; every run of the kit does it.
// Usage: cut-stills.mjs [--out <dir>]
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { cutStills } from './session.mjs';

const KIT = path.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const out = args.includes('--out') ? args[args.indexOf('--out') + 1] : path.join(KIT, '..', 'static', 'snapshots');
const manifest = JSON.parse(fs.readFileSync(path.join(KIT, 'stills.json'), 'utf8'));
cutStills(manifest, path.join(KIT, 'capture'), out);
// The finished to-do app's screen is a single captured frame, copied as it is.
fs.copyFileSync(path.join(KIT, 'capture', manifest.app.file), path.join(out, manifest.app.file));
console.log(`cut ${manifest.stills.length} stills into ${out}`);
