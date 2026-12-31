-- Disposable installation created by recovery_drill.py only.
DO $$
DECLARE
 w uuid := (SELECT id FROM workspaces);
 p uuid := (SELECT id FROM projects);
 t uuid := (SELECT id FROM ticket_work);
 o uuid := (SELECT id FROM owner_sessions ORDER BY created_at DESC LIMIT 1);
 a uuid := gen_random_uuid();
 d uuid := gen_random_uuid();
 profile uuid := gen_random_uuid();
 binding uuid := gen_random_uuid();
 s uuid := gen_random_uuid();
 snap uuid := gen_random_uuid();
 run uuid := gen_random_uuid();
 snap_text text := json_build_object('ticket',json_build_object('id',t))::text;
 payload bytea := convert_to('embedded recovery bytes','UTF8');
BEGIN
 INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES(w,p,gen_random_uuid(),'spec','Drill','Restore this document');
 INSERT INTO legacy_imports VALUES(w,now(),repeat('a',64),'{}');
 INSERT INTO project_attachment_blobs VALUES(w,p,gen_random_uuid(),now(),'text/plain',payload,length(payload),encode(sha256(payload),'hex'));
 INSERT INTO actors(id,workspace_id,role) VALUES(a,w,'agent');
 INSERT INTO execution_devices(workspace_id,id,label,public_id) VALUES(w,d,'Drill',gen_random_uuid());
 INSERT INTO agent_instances(workspace_id,device_id,id,actor_id,provider,profile_label) VALUES(w,d,profile,a,'drill','test');
 INSERT INTO workspace_bindings VALUES(w,p,d,binding,'/drill','main',false);
 INSERT INTO collaboration_sessions(workspace_id,project_id,id,actor_id,device_id,profile_id,native_id,binding_id)
 VALUES(w,p,s,a,d,profile,'drill',binding);
 INSERT INTO agent_grants(workspace_id,id,project_id,session_id,verifier,scopes,issued_by,expires_at)
 VALUES(w,gen_random_uuid(),p,s,sha256(uuid_send(gen_random_uuid())),ARRAY['read'],o,now()+interval '1 hour');
 INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest)
 VALUES(w,p,t,snap,snap_text,encode(sha256(convert_to(snap_text,'UTF8')),'hex'));
 INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report,started_at,ended_at,state)
 VALUES(w,p,run,t,s,1,snap,'{}',now(),clock_timestamp(),'completed');
 INSERT INTO execution_results(workspace_id,project_id,id,execution_id,payload)
 VALUES(w,p,gen_random_uuid(),run,'{"result":"recovery evidence"}');
END $$;
