insert into report_definitions (report_key, version, label_th, category, is_sensitive, contract_json)
values
  ('sales_bill_discount', '1.0.0', 'รายงานส่วนลดท้ายบิล', 'SALES', true, '{"periodParams":["dateFrom","dateTo"]}'),
  ('sales_item_loss', '1.0.0', 'รายงานขายสินค้าขายขาดทุน', 'SALES', true, '{"periodParams":["dateFrom","dateTo"]}');

alter table notification_schedule_reports
  drop constraint notification_schedule_reports_position_check,
  add constraint notification_schedule_reports_position_check check (position between 1 and 13);
alter table notification_run_reports
  drop constraint notification_run_reports_position_check,
  add constraint notification_run_reports_position_check check (position is null or position between 1 and 13);
alter table dashboard_refreshes
  drop constraint dashboard_refreshes_total_check,
  add constraint dashboard_refreshes_total_check check (total between 1 and 13);
alter table dashboard_generations
  drop constraint dashboard_generations_total_check,
  add constraint dashboard_generations_total_check check (total between 1 and 13);
alter table dashboard_generation_reports
  drop constraint dashboard_generation_reports_position_check,
  add constraint dashboard_generation_reports_position_check check (position between 1 and 13);

alter table report_runs
  drop constraint report_runs_source_check,
  add constraint report_runs_source_check check (source in ('DASHBOARD', 'SCHEDULE', 'BACKGROUND', 'ADMIN'));
