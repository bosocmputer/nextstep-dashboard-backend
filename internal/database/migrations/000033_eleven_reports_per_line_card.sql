alter table notification_schedule_reports
  drop constraint notification_schedule_reports_position_check,
  add constraint notification_schedule_reports_position_check
    check (position between 1 and 11);

alter table notification_run_reports
  drop constraint notification_run_reports_position_check,
  add constraint notification_run_reports_position_check
    check (position is null or position between 1 and 11);
