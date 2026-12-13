package domain

// TrackColors — палитра треков без сохранённого стиля.
// Нулевой цвет получает первый трек сеанса.
var TrackColors = []string{
	"#ff3b30",
	"#007aff",
	"#34c759",
	"#af52de",
	"#ff9500",
	"#5ac8fa",
	"#ff2d55",
	"#5856d6",
}

// DefaultStyle возвращает стиль из палитры для номера трека, считая с единицы.
// После восьми цветов палитра начинается сначала.
func DefaultStyle(id int) Style {
	color := TrackColors[0]
	if id > 0 {
		color = TrackColors[(id-1)%len(TrackColors)]
	}
	return Style{
		LineColor:       color,
		LineWidth:       2,
		PointColor:      color,
		PointRadius:     2,
		LineOpacity:     0.9,
		PointOpacity:    0.9,
		CommentFontSize: 12,
		ShowLine:        true,
	}
}

// Point — одна точка трека.
// Смещения подписей хранятся указателями: nil значит «пользователь ещё не двигал табличку».
type Point struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Comment string  `json:"comment"`

	CommentOffsetX *float64 `json:"commentOffsetX,omitempty"`
	CommentOffsetY *float64 `json:"commentOffsetY,omitempty"`
	ShowCoords     bool     `json:"showCoords"`
	CoordOffsetX   *float64 `json:"coordOffsetX,omitempty"`
	CoordOffsetY   *float64 `json:"coordOffsetY,omitempty"`
}

// Style — оформление одного трека: линия, кружки и размер подписей.
type Style struct {
	LineColor       string  `json:"lineColor"`
	LineWidth       float64 `json:"lineWidth"`
	PointColor      string  `json:"pointColor"`
	PointRadius     float64 `json:"pointRadius"`
	LineOpacity     float64 `json:"lineOpacity"`
	PointOpacity    float64 `json:"pointOpacity"`
	CommentFontSize int     `json:"commentFontSize"`
	ShowLine        bool    `json:"showLine"`
}

// Track — упорядоченные точки одной группы файла.
type Track struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	SourcePath string  `json:"sourcePath"`
	GroupIndex int     `json:"groupIndex"`
	Format     string  `json:"format"`
	Points     []Point `json:"points"`
	Visible    bool    `json:"visible"`
	Style      Style   `json:"style"`
}

// LoadStats — итог чтения одного файла: сколько точек взято, сколько пропущено и почему.
type LoadStats struct {
	FileFormat    string         `json:"fileFormat"`
	RowsTotal     int            `json:"rowsTotal"`
	PointsLoaded  int            `json:"pointsLoaded"`
	PointsSkipped int            `json:"pointsSkipped"`
	SkipReasons   map[string]int `json:"skipReasons"`
	Groups        int            `json:"groups"`
	Warnings      []string       `json:"warnings"`
	LatColumn     int            `json:"latColumn"`
	LonColumn     int            `json:"lonColumn"`
	CommentColumn int            `json:"commentColumn"` // -1 when there is no comment column
	Ambiguous     bool           `json:"ambiguous"`
}

// StatusLine собирает текст строки состояния: имя файла, число точек и причины пропуска.
func (s LoadStats) StatusLine(fileName string) string {
	line := "Загружено: " + itoa(s.PointsLoaded) + " точек в " + itoa(s.Groups) + " группах"
	if fileName != "" {
		line = fileName + " — " + line
	}
	if s.PointsSkipped > 0 {
		line += " (пропущено " + itoa(s.PointsSkipped)
		if extra := JoinSkipReasons(s.SkipReasons); extra != "" {
			line += ": " + extra
		}
		line += ")"
	}
	return line
}

func itoa(n int) string {
	return strconvFormat(float64(n), 0)
}
