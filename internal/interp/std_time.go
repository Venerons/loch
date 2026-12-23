package interp

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

const (
	secondsPerDay      = 24 * 60 * 60
	microsecondsPerDay = secondsPerDay * 1_000_000

	maxYear = 9999 // ISO 8601 writes the years with four digits

	// The limits of the numbers of days and months that can be added to a date.
	// Any larger number would lead out of the years that are allowed.
	maxMonths = (maxYear + 1) * 12
	maxDays   = maxMonths * 31
)

// timeFunctions returns the functions and methods of std/time. They are declared,
// and described, in the file time.loch of the package stdlib.
//
// The calendar is that of the package time of Go, but the texts are read and
// written here: the formats of Go follow RFC 3339, which is not the same as ISO
// 8601.
func (in *Interpreter) timeFunctions() map[string]nativeFunction {
	// result makes a function that returns a struct from one that returns its
	// fields.
	result := func(f func(pos token.Position, arguments []Value) []Value) nativeFunction {
		return func(pos token.Position, arguments []Value) []Value {
			return []Value{structValue(in.resultType(), f(pos, arguments))}
		}
	}
	return map[string]nativeFunction{
		"sleep": func(pos token.Position, arguments []Value) []Value {
			in.wakeAfter(arguments[0].asFloat())
			in.suspend(pos)
			return nil
		},
		"now": func(_ token.Position, _ []Value) []Value {
			return []Value{momentOf(time.Now())}
		},
		"clock": func(_ token.Position, _ []Value) []Value {
			return []Value{floatValue(time.Since(in.started).Seconds())} // it does not depend on the clock
		},

		"date": result(func(pos token.Position, arguments []Value) []Value {
			return dateFields(checkDate(pos, arguments))
		}),
		"today": result(func(_ token.Position, _ []Value) []Value {
			return dateFields(time.Now().In(in.Location))
		}),
		"parse_date": result(func(pos token.Position, arguments []Value) []Value {
			text := arguments[0].asString()
			day, err := parseDate(text)
			if err != nil {
				throw(pos, types.ConversionError, "cannot convert %q to a date: %v", text, err)
			}
			return dateFields(day)
		}),
		"Date.weekday": func(pos token.Position, arguments []Value) []Value {
			weekday := dayOf(pos, arguments[0]).Weekday()
			if weekday == time.Sunday { // which is 0 in Go
				weekday = 7
			}
			return []Value{intValue(int64(weekday))}
		},
		"Date.add_days": result(func(pos token.Position, arguments []Value) []Value {
			day, count := dayOf(pos, arguments[0]), arguments[1].asInt()
			if count < -maxDays || count > maxDays {
				throwOutOfRange(pos)
			}
			return dateFields(checkYear(pos, day.AddDate(0, 0, int(count))))
		}),
		"Date.add_months": result(func(pos token.Position, arguments []Value) []Value {
			day, count := dayOf(pos, arguments[0]), arguments[1].asInt()
			if count < -maxMonths || count > maxMonths {
				throwOutOfRange(pos)
			}
			// AddDate would turn January 31 into March 3, so it is used only on
			// the first day of the month.
			first := checkYear(pos, day.AddDate(0, int(count), 1-day.Day()))
			last := first.AddDate(0, 1, -1).Day()
			return dateFields(first.AddDate(0, 0, min(day.Day(), last)-1))
		}),
		"Date.days_until": func(pos token.Position, arguments []Value) []Value {
			from, to := dayOf(pos, arguments[0]), dayOf(pos, arguments[1])
			return []Value{intValue((to.Unix() - from.Unix()) / secondsPerDay)}
		},
		"Date.moment": func(pos token.Position, arguments []Value) []Value {
			return []Value{momentOf(startOfDay(dayOf(pos, arguments[0]), in.Location))}
		},
		"Date.utc_moment": func(pos token.Position, arguments []Value) []Value {
			return []Value{momentOf(dayOf(pos, arguments[0]))}
		},
		"Date.__compare": func(_ token.Position, arguments []Value) []Value {
			x, y := arguments[0].asStruct().fields, arguments[1].asStruct().fields
			order := 0
			for i := range x {
				order = cmp.Or(order, cmp.Compare(x[i].asInt(), y[i].asInt()))
			}
			return []Value{intValue(int64(order))}
		},
		"Date.__tostring": func(_ token.Position, arguments []Value) []Value {
			return []Value{stringValue(formatDate(arguments[0].asStruct().fields))}
		},

		"local": result(func(pos token.Position, arguments []Value) []Value {
			return dateTimeFields(pos, arguments[0].asFloat(), in.Location)
		}),
		"utc": result(func(pos token.Position, arguments []Value) []Value {
			return dateTimeFields(pos, arguments[0].asFloat(), time.UTC)
		}),
		"parse_date_time": result(func(pos token.Position, arguments []Value) []Value {
			text := arguments[0].asString()
			fields, err := parseDateTime(text)
			if err != nil {
				throw(pos, types.ConversionError, "cannot convert %q to a date and time: %v", text, err)
			}
			return fields
		}),
		"DateTime.date": result(func(_ token.Position, arguments []Value) []Value {
			return append([]Value(nil), arguments[0].asStruct().fields[:3]...)
		}),
		"DateTime.moment": func(pos token.Position, arguments []Value) []Value {
			return []Value{floatValue(float64(microseconds(pos, arguments[0])) / 1e6)}
		},
		"DateTime.__compare": func(pos token.Position, arguments []Value) []Value {
			order := cmp.Compare(microseconds(pos, arguments[0]), microseconds(pos, arguments[1]))
			return []Value{intValue(int64(order))}
		},
		"DateTime.__tostring": func(_ token.Position, arguments []Value) []Value {
			return []Value{stringValue(formatDateTime(arguments[0].asStruct().fields))}
		},
	}
}

// momentOf returns a moment as Loch represents it: the seconds since 1970.
func momentOf(t time.Time) Value {
	return floatValue(float64(t.UnixMicro()) / 1e6)
}

func throwOutOfRange(pos token.Position) {
	throw(pos, types.ArgumentError, "the resulting date would not be in a year from 0 to %d", maxYear)
}

// checkYear verifies the result of an operation on dates.
func checkYear(pos token.Position, t time.Time) time.Time {
	if t.Year() < 0 || t.Year() > maxYear {
		throwOutOfRange(pos)
	}
	return t
}

// dateFields returns the fields of the Date of the day that contains t.
func dateFields(t time.Time) []Value {
	return []Value{intValue(int64(t.Year())), intValue(int64(t.Month())), intValue(int64(t.Day()))}
}

// newDay returns the beginning of a day in UTC, which is how days are represented
// here. If the day does not exist, ok is false.
func newDay(year, month, day int64) (t time.Time, ok bool) {
	if year < 0 || year > maxYear || month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}
	t = time.Date(int(year), time.Month(month), int(day), 0, 0, 0, 0, time.UTC)
	return t, t.Day() == int(day) // February 30 becomes March 1 or 2
}

// checkDate returns the day with the given year, month and day, which could come
// from a struct literal and be wrong.
func checkDate(pos token.Position, fields []Value) time.Time {
	day, ok := newDay(fields[0].asInt(), fields[1].asInt(), fields[2].asInt())
	if !ok {
		throw(pos, types.ArgumentError, "the day %s does not exist, or is not in a year from 0 to %d", formatDate(fields), maxYear)
	}
	return day
}

// dayOf returns the day that a Date represents.
func dayOf(pos token.Position, date Value) time.Time {
	return checkDate(pos, date.asStruct().fields)
}

// startOfDay returns the first moment of a day in a time zone. It is almost always
// midnight, but in some places the clocks change at that time.
func startOfDay(day time.Time, location *time.Location) time.Time {
	t := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, location)
	start, end := t.ZoneBounds() // when the current offset begins and ends
	if t.Day() != day.Day() {
		// The clocks go forward at midnight, which does not exist: the day begins
		// with the new offset.
		return end
	}
	if start.IsZero() {
		return t
	}
	// If the clocks have just gone back, midnight has occurred twice.
	_, offset := t.Zone()
	_, previous := start.Add(-time.Second).Zone()
	earlier := t.Add(-time.Duration(previous-offset) * time.Second)
	if previous > offset && earlier.Before(start) {
		return earlier
	}
	return t
}

// dateTimeFields returns the fields of the DateTime of a moment.
func dateTimeFields(pos token.Position, moment float64, location *time.Location) []Value {
	// The first condition also excludes NaN. The limit prevents overflows.
	if !(math.Abs(moment) <= maxDays*secondsPerDay) {
		throw(pos, types.ArgumentError, "the moment %s is not in a year from 0 to %d", types.FormatFloat(moment), maxYear)
	}
	t := time.UnixMicro(int64(math.Round(moment * 1e6))).In(location)
	// Before the time zones, each place had its own time, and the offset was not a
	// whole number of minutes. ISO 8601 cannot represent it.
	_, seconds := t.Zone()
	offset := int(math.Round(float64(seconds)/60)) * 60
	t = t.In(time.FixedZone("", offset))
	if t.Year() < 0 || t.Year() > maxYear {
		throw(pos, types.ArgumentError, "the moment %s is not in a year from 0 to %d", types.FormatFloat(moment), maxYear)
	}
	return newDateTime(t, int64(t.Hour()), int64(t.Minute()), int64(t.Second()), int64(t.Nanosecond()/1000), offset)
}

func newDateTime(day time.Time, hour, minute, second, microsecond int64, offset int) []Value {
	return append(dateFields(day), intValue(hour), intValue(minute), intValue(second), intValue(microsecond), floatValue(float64(offset)))
}

// microseconds returns the moment that a DateTime represents, in microseconds
// since 1970. Its fields could be wrong, if it comes from a struct literal.
func microseconds(pos token.Position, dateTime Value) int64 {
	fields := dateTime.asStruct().fields
	day := checkDate(pos, fields[:3])
	inRange := func(index int, limit int64) bool {
		return 0 <= fields[index].asInt() && fields[index].asInt() < limit
	}
	offset := fields[7].asFloat()
	if !inRange(3, 24) || !inRange(4, 60) || !inRange(5, 60) || !inRange(6, 1_000_000) ||
		!(math.Abs(offset) < secondsPerDay) || math.Mod(offset, 60) != 0 {
		throw(pos, types.ArgumentError, "%s is not a valid date and time", formatDateTime(fields))
	}
	seconds := day.Unix() + fields[3].asInt()*3600 + fields[4].asInt()*60 + fields[5].asInt() - int64(offset)
	return seconds*1_000_000 + fields[6].asInt()
}

func formatDate(fields []Value) string {
	return fmt.Sprintf("%04d-%02d-%02d", fields[0].asInt(), fields[1].asInt(), fields[2].asInt())
}

func formatDateTime(fields []Value) string {
	text := fmt.Sprintf("%sT%02d:%02d:%02d", formatDate(fields), fields[3].asInt(), fields[4].asInt(), fields[5].asInt())
	if microsecond := fields[6].asInt(); microsecond != 0 {
		text += "." + strings.TrimRight(fmt.Sprintf("%06d", microsecond), "0")
	}
	offset := fields[7].asFloat()
	if offset == 0 {
		return text + "Z"
	}
	sign, minutes := "+", int64(math.Abs(offset)/60)
	if offset < 0 {
		sign = "-"
	}
	return text + fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

var (
	datePattern     = regexp.MustCompile(`^(\d{4})-(\d\d)-(\d\d)$`)
	dateTimePattern = regexp.MustCompile(`^([^T]*)T(\d\d):(\d\d)(?::(\d\d)(?:[.,](\d+))?)?(Z|([+-]\d\d)(?::(\d\d))?)?$`)
)

// number converts some digits, which can be missing: in this case, it is 0.
func number(digits string) int64 {
	n, _ := strconv.ParseInt(digits, 10, 64)
	return n
}

// parseDate reads a date in the format of ISO 8601.
func parseDate(text string) (time.Time, error) {
	parts := datePattern.FindStringSubmatch(text)
	if parts == nil {
		return time.Time{}, fmt.Errorf("it must be written as 2027-01-31")
	}
	day, ok := newDay(number(parts[1]), number(parts[2]), number(parts[3]))
	if !ok {
		return time.Time{}, fmt.Errorf("this day does not exist")
	}
	return day, nil
}

// parseDateTime reads a date and time in the format of ISO 8601, and returns the
// fields of the DateTime.
func parseDateTime(text string) ([]Value, error) {
	parts := dateTimePattern.FindStringSubmatch(text)
	if parts == nil {
		return nil, fmt.Errorf("it must be written as 2027-01-31T15:04:05+01:00")
	}
	day, err := parseDate(parts[1])
	if err != nil {
		return nil, err
	}
	hour, minute, second := number(parts[2]), number(parts[3]), number(parts[4])
	if hour > 23 || minute > 59 || second > 59 {
		return nil, fmt.Errorf("this time does not exist")
	}
	// The digits after the sixth are ignored.
	microsecond := number((parts[5] + "000000")[:6])

	zone := parts[6]
	if zone == "" {
		return nil, fmt.Errorf("the offset from UTC is missing: write Z, or an offset such as +01:00")
	}
	hours, minutes := number(strings.TrimLeft(parts[7], "+-")), number(parts[8])
	offset := int(hours*60+minutes) * 60
	if hours > 23 || minutes > 59 || offset == 0 && zone[0] == '-' {
		return nil, fmt.Errorf("the offset %s does not exist", zone)
	}
	if zone[0] == '-' {
		offset = -offset
	}
	return newDateTime(day, hour, minute, second, microsecond, offset), nil
}
