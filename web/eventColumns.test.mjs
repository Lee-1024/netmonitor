import test from 'node:test';
import assert from 'node:assert/strict';
import {eventColumns} from './src/eventColumns.ts';

test('HTTP preserves zero latency and the request identifier', () => {
  const row = eventColumns({kind:'http_response',payload:{status:204,header_duration_ns:0,request_id:'a'}});
  assert.equal(row.status,204);
  assert.equal(row.header_duration_ns,0);
  assert.equal(row.request_id,'a');
});

test('incoming UDP reverses endpoints and unknown direction stays unknown', () => {
  const payload = {source:'a',destination:'b'};
  const project = outgoing => eventColumns({kind:'udp_flow',payload:{...payload,outgoing}});
  assert.equal(project(false).local_endpoint,'b');
  assert.equal(project(false).remote_endpoint,'a');
  assert.equal(project(true).local_endpoint,'a');
  assert.equal(project(undefined).local_endpoint,undefined);
});

test('DNS keeps zero codes and ignores malformed questions', () => {
  const row = eventColumns({kind:'dns_packet',payload:{id:0,response:true,rcode:0,questions:[null,{name:'example.org'}]}});
  assert.equal(row.dns_transaction,'0');
  assert.equal(row.dns_detail,'应答 · example.org · RCODE 0');
});

test('process labels deduplicate owners and discard invalid PIDs', () => {
  const owner = {comm:'worker',pid:9};
  assert.equal(eventColumns({payload:{owners:[owner,owner,null,{pid:-1}]}}).associated_process,'worker (PID 9)');
  assert.equal(eventColumns({payload:null}).associated_process,undefined);
});

test('loopback separates sender and receiver candidates', () => {
  const row = eventColumns({kind:'udp_flow',payload:{direction:'loopback',outgoing:false,sender_candidates:[{pid:1}],owner_candidates:[{pid:2}]}});
  assert.equal(row.udp_direction,'本机回环');
  assert.equal(row.udp_owners,'发送 PID 1、接收 PID 2');
});

import {canOpen, readView, viewHash, displayTime} from './src/viewState.ts';

test('console limits management routes to the appropriate identity', () => {
  for (const role of ['viewer','analyst',undefined]) {
    for (const page of [3,9,11]) assert.equal(canOpen(page,role),false);
    assert.equal(canOpen(2,role),true);
  }
  assert.equal(canOpen(9,'admin'),true);
  assert.equal(canOpen(9,undefined,false),false);
  assert.equal(canOpen(11,undefined,false),true);
  assert.equal(canOpen(99,'admin'),false);
});

test('links retain only filters for the current page', () => {
  const link = viewHash(2,{host_id:'主机 A',q:'a&b',token:'secret',password:'secret',before:'22',from:'2026-01-01T08:00:00+08:00'});
  assert.equal(link.includes('secret'),false);
  assert.deepEqual(readView(link),{page:2,fields:{host_id:'主机 A',q:'a&b',from:'2026-01-01T00:00:00.000Z'}});
  assert.deepEqual(readView(viewHash(4,{direction:'in',q:'ignore',from:'bad'})).fields,{direction:'in'});
  assert.deepEqual(readView(viewHash(10,{http_status:'204',host_id:'test'})).fields,{http_status:'204',host_id:'test'});
});

test('timestamps use the browser timezone and preserve missing values', () => {
  assert.equal(displayTime('2026-01-01T08:00:00+08:00'),displayTime('2026-01-01T00:00:00Z'));
  assert.equal(displayTime('bad timestamp'),'—');
});
