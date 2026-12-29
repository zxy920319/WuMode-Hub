// Run from the Hub root against a synthetic CLI cohort export.
import { readFileSync, writeFileSync } from 'node:fs';
import { stripTypeScriptTypes } from 'node:module';
import { join } from 'node:path';
const src = p => readFileSync('apps/web/src/'+p,'utf8');
const session = src('ticket-sessions.tsx');
const code = src('board-route.ts') + '\n' + session.slice(session.indexOf('export function handoff('),session.indexOf('export function TicketSession('));
globalThis.location = {origin:'https://example.invalid', pathname:'/'};
const {handoff} = await import('data:text/javascript,'+encodeURIComponent(stripTypeScriptTypes(code)));
const dir=process.argv[2];
const data=JSON.parse(readFileSync(join(dir,'cohort.json'),'utf8'));
const notes=Object.fromEntries(data.map(row=>[row.key,handoff(row.card,{Provider:'fixture',ID:'test',Device:'mock'},'P')]));
writeFileSync(join(dir,'notes.json'),JSON.stringify(notes));
