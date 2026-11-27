alter table tenants add column stock_nonnegative_enabled boolean not null default false;

insert into report_definitions (report_key, version, label_th, category, is_sensitive, contract_json)
values ('stock_balance_nonnegative', '1.0.0', 'รายงานสต็อกคงเหลือ (ไม่รวมมูลค่าติดลบ)', 'INVENTORY', true, '{"periodParams":["asOfDate"]}');

-- Dashboard overview and refresh can cover every report a recipient may open.
-- LINE retains the existing per-message report limit.
alter table dashboard_refreshes
  drop constraint dashboard_refreshes_total_check,
  add constraint dashboard_refreshes_total_check check (total between 1 and 11);

alter table dashboard_generations
  drop constraint dashboard_generations_total_check,
  add constraint dashboard_generations_total_check check (total between 1 and 11);

alter table dashboard_generation_reports
  drop constraint dashboard_generation_reports_position_check,
  add constraint dashboard_generation_reports_position_check check (position between 1 and 11);
