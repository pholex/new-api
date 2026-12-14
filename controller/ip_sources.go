package controller

import (
	"net/http"
	"net/netip"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/oschwald/maxminddb-golang/v2"
)

func GetSelfIPSources(c *gin.Context) {
	id := c.GetInt("id")
	if id <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	serveIPSources(c, id)
}

func GetIPSources(c *gin.Context) {
	serveIPSources(c, 0)
}

func serveIPSources(c *gin.Context, userID int) {
	start, end, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	if end-start > 31*86400 {
		common.ApiErrorT(c, "Select a range of up to 31 days")
		return
	}
	ip := strings.TrimSpace(c.Query("ip"))
	if ip != "" {
		addr, err := netip.ParseAddr(ip)
		if err != nil || addr.Zone() != "" {
			common.ApiErrorT(c, "Invalid IP address")
			return
		}
		ip = addr.String()
	}
	filter := model.LogFilter{StartTimestamp: start, EndTimestamp: end, IP: ip, ModelName: c.Query("model_name")}
	if userID == 0 {
		filter.Username = c.Query("username")
	} else if _, err := limitLogTimeRange(start, end); err != nil {
		common.ApiError(c, err)
		return
	}
	rows, err := model.GetIPSources(c.Request.Context(), filter, userID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	locations := map[string]string{}
	if path := os.Getenv("GEOIP_CITY_DB"); path != "" {
		if db, err := maxminddb.Open(path); err == nil {
			defer db.Close()
			for _, row := range rows {
				if _, ok := locations[row.IP]; ok || row.IP == "" {
					continue
				}
				locations[row.IP] = sourceLocation(db, row.IP, c.Query("lang"))
			}
		}
	}
	common.ApiSuccess(c, gin.H{"rows": rows, "locations": locations})
}

func sourceLocation(db *maxminddb.Reader, ip, lang string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	type place struct {
		Names map[string]string `maxminddb:"names"`
	}
	var city struct {
		Country      place   `maxminddb:"country"`
		Subdivisions []place `maxminddb:"subdivisions"`
		City         place   `maxminddb:"city"`
	}
	if db.Lookup(addr).Decode(&city) != nil {
		return ""
	}
	parts := []string{}
	for _, p := range append(append([]place{city.Country}, city.Subdivisions...), city.City) {
		name := p.Names[lang]
		if name == "" {
			name = p.Names["en"]
		}
		if name != "" && (len(parts) == 0 || parts[len(parts)-1] != name) {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, " · ")
}
