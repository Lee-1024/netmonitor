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
