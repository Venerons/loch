package interp

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the time zones, if the computer does not have them
)

// TestTimeZones verifies the functions of std/time that depend on the time zone
// of the computer.
func TestTimeZones(t *testing.T) {
	tests := []struct{ name, zone, expression, want string }{
		{"winter", "Europe/Rome", "time.local(1801407845)", "2027-01-31T16:04:05+01:00"},
		{"summer", "Europe/Rome", "time.local(1816000000)", "2027-07-19T14:26:40+02:00"},
		{"another day", "Asia/Tokyo", "time.local(1801407845).date()", "2027-02-01"},
		{"offset with minutes", "America/St_Johns", "time.local(1801407845)", "2027-01-31T11:34:05-03:30"},
		// In 1800 the offset of Rome was 49 minutes and 56 seconds.
		{"offset with seconds", "Europe/Rome", "time.local(-5364662400)", "1800-01-01T00:50:00+00:50"},
		{"the same moment", "Europe/Rome", "time.local(-5364662400).moment() == -5364662400", "true"},

		{"start of a day", "Europe/Rome", "time.utc(time.date(2027, 1, 31).moment())", "2027-01-30T23:00:00Z"},
		{"start of a day in UTC", "Europe/Rome", "time.utc(time.date(2027, 1, 31).utc_moment())", "2027-01-31T00:00:00Z"},
		{"a day of 23 hours", "Europe/Rome", "(time.date(2027, 3, 29).moment() - time.date(2027, 3, 28).moment()) / time.hour", "23"},
		// The clocks went from 0:00 to 1:00.
		{"without midnight, west", "America/Sao_Paulo", "time.local(time.date(2018, 11, 4).moment())", "2018-11-04T01:00:00-02:00"},
		{"without midnight, east", "Asia/Beirut", "time.local(time.date(2022, 3, 27).moment())", "2022-03-27T01:00:00+03:00"},
		// The clocks went from 1:00 to 0:00.
		{"two midnights, west", "America/Havana", "time.local(time.date(2022, 11, 6).moment())", "2022-11-06T00:00:00-04:00"},
		{"two midnights, east", "Asia/Amman", "time.local(time.date(2021, 10, 29).moment())", "2021-10-29T00:00:00+03:00"},
		// The clocks went from 0:00 to 23:00 of the day before.
		{"midnight after a change", "America/Sao_Paulo", "time.local(time.date(2018, 2, 18).moment())", "2018-02-18T00:00:00-03:00"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			location, err := time.LoadLocation(test.zone)
			if err != nil {
				t.Fatal(err)
			}
			program := parseProgram(t, "import \"std/time\"\nprintln("+test.expression+")")
			if mistakes := check(program, false); len(mistakes) > 0 {
				t.Fatal(mistakes)
			}
			var output strings.Builder
			in := New(&output)
			in.Location = location
			if err := in.Run(program); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(output.String()); got != test.want {
				t.Errorf("got %s, want %s", got, test.want)
			}
		})
	}
}
