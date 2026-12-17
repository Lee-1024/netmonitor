import { DatePicker } from "antd";
import dayjs from "dayjs";
import "dayjs/locale/zh-cn";

interface LocalDateTimeProps {
  value: string;
  onChange: (value: string) => void;
}

export function LocalDateTime({ value, onChange }: LocalDateTimeProps) {
  return (
    <DatePicker
      value={value ? dayjs(value).locale("zh-cn") : null}
      showTime={{ format: "HH:mm" }}
      format="YYYY-MM-DD HH:mm"
      placeholder="选择日期和时间"
      onChange={date => onChange(date?.format("YYYY-MM-DDTHH:mm") ?? "")}
    />
  );
}
