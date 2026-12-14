package controller

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

// Redis time gives every replica the same rolling windows. Check every
// dimension before adding a request so one exhausted IP cannot drain the
// site budget. Each member expires independently of later requests.
var takeRegistrationSlots = redis.NewScript(`
if redis.replicate_commands then redis.replicate_commands() end
local clock = redis.call('TIME')
local now = clock[1] * 1000 + math.floor(clock[2] / 1000)
local retry = 0
for i, key in ipairs(KEYS) do
  local limit = tonumber(ARGV[2*i])
  local window = tonumber(ARGV[2*i+1])
  redis.call('ZREMRANGEBYSCORE', key, '-inf', now-window)
  if not redis.call('ZSCORE', key, ARGV[1]) then
    local excess = redis.call('ZCARD', key) - limit
    if excess >= 0 then
      local entry = redis.call('ZRANGE', key, excess, excess, 'WITHSCORES')
      retry = math.max(retry, tonumber(entry[2])+window-now)
    end
  end
end
if retry > 0 then return math.ceil(retry/1000) end
for i, key in ipairs(KEYS) do
  redis.call('ZADD', key, 'NX', now, ARGV[1])
  redis.call('PEXPIRE', key, ARGV[2*i+1])
end
return 0
`)

var releaseRegistrationSlots = redis.NewScript(`
for _, key in ipairs(KEYS) do
  redis.call('ZREM', key, ARGV[1])
end
return 0
`)

const (
	registrationLimitsOption       = "RegistrationLimits"
	registrationLimitsActiveOption = "RegistrationLimitsActive"
	registrationNamespace          = "rateLimit:{registration}:v1:"
	registrationCookie             = "__Host-registration"
	registrationDay                = 24 * time.Hour
)

type registrationLimits struct {
	IPShort        int `json:"ip_short"`
	IPDay          int `json:"ip_day"`
	NetworkDay     int `json:"network_day"`
	SiteMinute     int `json:"site_minute"`
	EmailHour      int `json:"email_hour"`
	CreatedIP      int `json:"created_ip"`
	CreatedBrowser int `json:"created_browser"`
	CreatedSite    int `json:"created_site"`
}

func parseRegistrationLimits(raw string) (registrationLimits, bool) {
	var limits registrationLimits
	if common.UnmarshalJsonStr(raw, &limits) != nil {
		return registrationLimits{}, false
	}
	for _, v := range []int{
		limits.IPShort, limits.IPDay, limits.NetworkDay, limits.SiteMinute,
		limits.EmailHour, limits.CreatedIP, limits.CreatedBrowser, limits.CreatedSite,
	} {
		if v < 1 || v > 100000 {
			return registrationLimits{}, false
		}
	}
	return limits, true
}

// Read one complete policy for the entire registration, including its reservation.
func currentRegistrationLimits() registrationLimits {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[registrationLimitsOption]
	common.OptionMapRWMutex.RUnlock()
	if raw != "" {
		if limits, valid := parseRegistrationLimits(raw); valid {
			return limits
		}
	}
	return registrationLimits{
		IPShort: 3, IPDay: 5, NetworkDay: 2, SiteMinute: 2, EmailHour: 3,
		CreatedIP: 2, CreatedBrowser: 2, CreatedSite: 20,
	}
}

func registrationLimitsEnabled() bool {
	return common.GetEnvOrDefaultBool("REGISTRATION_RATE_LIMIT_ENABLED", common.RedisEnabled)
}

type registrationLimit struct {
	key     string
	maximum int
	window  time.Duration
}

type registrationReservation struct {
	keys   []string
	member string
}

func takeRegistrationLimits(c *gin.Context, limits ...registrationLimit) (*registrationReservation, bool) {
	reservation := &registrationReservation{member: uuid.NewString()}
	args := []any{reservation.member}
	for _, limit := range limits {
		reservation.keys = append(reservation.keys, registrationNamespace+limit.key)
		args = append(args, limit.maximum, limit.window.Milliseconds())
	}
	if common.RDB == nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return nil, false
	}
	retry, err := takeRegistrationSlots.Run(c.Request.Context(), common.RDB, reservation.keys, args...).Int64()
	if err != nil {
		common.SysError(common.LogText("Registration rate limiter unavailable"))
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return nil, false
	}
	if retry > 0 {
		c.Header("Retry-After", strconv.FormatInt(retry, 10))
		c.AbortWithStatus(http.StatusTooManyRequests)
		return nil, false
	}
	return reservation, true
}

// Only undo our own provisional slots. A disconnected client must not
// prevent rollback. On failure the reservation expires conservatively.
func (r *registrationReservation) release() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := releaseRegistrationSlots.Run(ctx, common.RDB, r.keys, r.member).Err(); err != nil {
		common.SysError(common.LogText("Failed to release registration reservation"))
	}
}

func (limits registrationLimits) limitRegistrationAttempt(c *gin.Context) (string, bool) {
	addr, err := netip.ParseAddr(c.ClientIP())
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return "", false
	}
	addr = addr.Unmap().WithZone("")
	bits := 64
	if addr.Is4() {
		bits = 24
	}
	network := netip.PrefixFrom(addr, bits).Masked()
	ip := common.GenerateHMAC("registration:ip:" + addr.String())
	subnet := common.GenerateHMAC("registration:network:" + network.String())
	_, ok := takeRegistrationLimits(c,
		registrationLimit{"ip:short:" + ip, limits.IPShort, 10 * time.Minute},
		registrationLimit{"ip:day:" + ip, limits.IPDay, registrationDay},
		registrationLimit{"network:" + subnet, limits.NetworkDay, registrationDay},
		registrationLimit{"site:attempt", limits.SiteMinute, time.Minute},
	)
	return ip, ok
}

func (limits registrationLimits) reserveRegistration(c *gin.Context, ip string) (*registrationReservation, bool) {
	// This host-only browser marker grants no authority. It is supplementary:
	// clearing cookies never resets IP or site limits.
	value, _ := c.Cookie(registrationCookie)
	device, err := uuid.Parse(value)
	if err != nil || device.Version() != 4 {
		device = uuid.New()
	}
	reservation, ok := takeRegistrationLimits(c,
		registrationLimit{"created:ip:" + ip, limits.CreatedIP, registrationDay},
		registrationLimit{"created:browser:" + common.GenerateHMAC("registration:browser:"+device.String()), limits.CreatedBrowser, registrationDay},
		registrationLimit{"site:created", limits.CreatedSite, registrationDay},
	)
	if ok {
		http.SetCookie(c.Writer, &http.Cookie{Name: registrationCookie, Value: device.String(), Path: "/", MaxAge: 86400, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	}
	return reservation, ok
}
