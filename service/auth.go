package service

import (
	"errors"
	"log"
	"math"
	"strings"
	"time"

	"mfncanvas/config"
	"mfncanvas/model"
	"mfncanvas/repository"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func normalizeCredits(value float64) float64 {
	return math.Round(value*100) / 100
}

type TokenClaims struct {
	UserID    string         `json:"userId"`
	Username  string         `json:"username"`
	Role      model.UserRole `json:"role"`
	SessionID string         `json:"sid"`
	jwt.RegisteredClaims
}

func EnsureDefaultAdmin() error {
	if strings.TrimSpace(config.Cfg.AdminUsername) == "" || strings.TrimSpace(config.Cfg.AdminPassword) == "" {
		return nil
	}
	WarnDefaultSecurityConfig()
	phone := strings.TrimSpace(config.Cfg.AdminPhone)
	hash, err := hashPassword(config.Cfg.AdminPassword)
	if err != nil {
		return err
	}
	hasAdmin, err := repository.HasAdmin()
	if err != nil {
		return err
	}
	if !hasAdmin {
		_, err = repository.SaveUser(model.User{
			ID:                newID("user"),
			Username:          strings.TrimSpace(config.Cfg.AdminUsername),
			Password:          hash,
			Phone:             phone,
			Role:              model.UserRoleAdmin,
			Status:            model.UserStatusActive,
			PasswordUpdatedAt: now(),
			CreatedAt:         now(),
			UpdatedAt:         now(),
		})
		return err
	}
	adminUser, ok, err := repository.GetUserByUsername(strings.TrimSpace(config.Cfg.AdminUsername))
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(adminUser.Phone) != "" || phone == "" {
		return nil
	}
	if occupied, exists, err := repository.GetUserByPhone(phone); err != nil {
		return err
	} else if exists && occupied.ID != adminUser.ID {
		log.Printf("WARNING: ADMIN_PHONE %s 已被其他账号占用，跳过管理员手机号补写", phone)
		return nil
	}
	adminUser.Phone = phone
	adminUser.UpdatedAt = now()
	_, err = repository.SaveUser(adminUser)
	return err
}

func ParseToken(tokenText string) (TokenClaims, error) {
	claims := TokenClaims{}
	token, err := jwt.ParseWithClaims(tokenText, &claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("登录状态无效")
		}
		return []byte(config.Cfg.JWTSecret), nil
	})
	if err != nil || !token.Valid {
		return TokenClaims{}, errors.New("登录状态无效")
	}
	return claims, nil
}

func CurrentAuthUser(tokenText string) (model.AuthUser, bool) {
	user, _, ok := AccessTokenUser(tokenText)
	return user, ok
}

func ListUsers(q model.Query) (model.UserList, error) {
	users, total, err := repository.ListUsers(q)
	if err != nil {
		return model.UserList{}, err
	}
	for i := range users {
		users[i].Password = ""
		normalizeUserDefaults(&users[i])
	}
	return model.UserList{Items: users, Total: int(total)}, nil
}

func SaveUser(user model.User, password string) (model.User, error) {
	isCreate := user.ID == ""
	if !isCreate {
		if saved, ok, err := repository.GetUserByID(user.ID); err == nil && ok && strings.TrimSpace(user.Username) == "" {
			user.Username = saved.Username
		}
	}
	var err error
	user.Username, err = ValidateAccountName(user.Username)
	if err != nil {
		return user, err
	}
	user.Phone = strings.TrimSpace(user.Phone)
	if user.Phone != "" {
		normalized, err := NormalizePhone(user.Phone)
		if err != nil {
			return user, err
		}
		user.Phone = normalized
		if existing, ok, err := repository.GetUserByPhone(user.Phone); err != nil {
			return user, err
		} else if ok && existing.ID != user.ID {
			return user, safeMessageError{message: "手机号已被占用"}
		}
	}
	if user.Role == "" || user.Role == model.UserRoleGuest {
		user.Role = model.UserRoleUser
	}
	if user.Status == "" {
		user.Status = model.UserStatusActive
	}
	if saved, ok, err := repository.GetUserByUsername(user.Username); err != nil {
		return user, err
	} else if ok && saved.ID != user.ID {
		return user, safeMessageError{message: "用户名已存在"}
	}
	if isCreate {
		user.ID = newID("user")
		user.CreatedAt = now()
	} else if saved, ok, err := repository.GetUserByID(user.ID); err != nil {
		return user, err
	} else if ok {
		user.CreatedAt = saved.CreatedAt
		user.Password = saved.Password
		if user.Phone == "" {
			user.Phone = saved.Phone
		}
		user.AvatarURL = saved.AvatarURL
		user.Credits = saved.Credits
		user.Extra = saved.Extra
		user.LastLoginAt = saved.LastLoginAt
		user.PasswordUpdatedAt = saved.PasswordUpdatedAt
	}
	if password != "" {
		if err := ValidatePassword(password); err != nil {
			return user, err
		}
		hash, err := hashPassword(password)
		if err != nil {
			return user, err
		}
		user.Password = hash
		user.PasswordUpdatedAt = now()
	}
	if isCreate && user.Password == "" {
		return user, safeMessageError{message: "密码不能为空"}
	}
	user.UpdatedAt = now()
	user, err = repository.SaveUser(user)
	user.Password = ""
	return user, err
}

func AdjustUserCredits(id string, credits float64) (model.User, error) {
	credits = normalizeCredits(credits)
	user, ok, err := repository.GetUserByID(id)
	if err != nil || !ok {
		if err != nil {
			return user, err
		}
		return user, safeMessageError{message: "用户不存在"}
	}
	oldCredits := user.Credits
	timestamp := now()
	user, err = repository.AdjustUserCreditsLots(id, credits, timestamp)
	if err == nil && oldCredits != credits {
		_, err = repository.SaveCreditLog(model.CreditLog{
			ID:        newID("credit"),
			UserID:    user.ID,
			Type:      model.CreditLogTypeAdminAdjust,
			Amount:    credits - oldCredits,
			Balance:   user.Credits,
			Remark:    "后台手动调整",
			CreatedAt: timestamp,
		})
	}
	user.Password = ""
	return user, err
}

func ConsumeUserCredits(userID string, modelName string, credits float64, path string, task ...any) error {
	credits = normalizeCredits(credits)
	var workflowTask any
	if len(task) > 0 {
		workflowTask = task[0]
	}
	if user, ok, err := repository.GetUserByID(userID); err == nil && ok && UsesQwenBilling(user) {
		// 千问免登用户：积分由宿主 MCP tool 控制台定价扣减，跳过自有算力账本。
		if workflowTask != nil {
			return repository.InsertWorkflowTask(workflowTask)
		}
		return nil
	}
	if credits <= 0 {
		if workflowTask != nil {
			return repository.InsertWorkflowTask(workflowTask)
		}
		return nil
	}
	timestamp := now()
	_, ok, err := repository.ConsumeUserCredits(userID, credits, timestamp, model.CreditLog{
		ID:        newID("credit"),
		UserID:    userID,
		Type:      model.CreditLogTypeAIConsume,
		Amount:    -credits,
		Remark:    "调用模型 " + modelName,
		CreatedAt: timestamp,
	}, workflowTask)
	if err != nil {
		return err
	}
	if !ok {
		return safeMessageError{message: "算力点不足"}
	}
	return nil
}

func RefundUserCredits(userID string, modelName string, credits float64, path string) error {
	credits = normalizeCredits(credits)
	if credits <= 0 {
		return nil
	}
	if user, ok, err := repository.GetUserByID(userID); err == nil && ok && UsesQwenBilling(user) {
		return nil
	}
	user, ok, err := repository.RefundUserCredits(userID, credits, now())
	if err != nil {
		return err
	}
	if !ok {
		return safeMessageError{message: "用户不存在"}
	}
	_, err = repository.SaveCreditLog(model.CreditLog{
		ID:        newID("credit"),
		UserID:    userID,
		Type:      model.CreditLogTypeAIRefund,
		Amount:    credits,
		Balance:   user.Credits,
		Remark:    "模型调用失败返还 " + modelName,
		CreatedAt: now(),
	})
	return err
}

func ListCreditLogs(q model.Query) (model.CreditLogList, error) {
	logs, total, err := repository.ListCreditLogs(q)
	if err != nil {
		return model.CreditLogList{}, err
	}
	return model.CreditLogList{Items: logs, Total: int(total)}, nil
}

func SaveCreditLog(log model.CreditLog) (model.CreditLog, error) {
	log.Amount = normalizeCredits(log.Amount)
	log.Balance = normalizeCredits(log.Balance)
	if log.ID == "" {
		log.ID = newID("credit")
		log.CreatedAt = now()
	}
	return repository.SaveCreditLog(log)
}

func DeleteCreditLog(id string) error {
	return repository.DeleteCreditLog(id)
}

func DeleteUser(id string) error {
	return repository.DeleteUser(id)
}

func GuestUser() model.AuthUser {
	return model.AuthUser{ID: "", Username: "guest", Role: model.UserRoleGuest}
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(hash), err
}

func compareBcrypt(hash string, password string) error {
	if strings.TrimSpace(hash) == "" {
		return bcrypt.ErrMismatchedHashAndPassword
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}

func now() string {
	return time.Now().Format(time.RFC3339)
}

func newID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func normalizeUserDefaults(user *model.User) {
	if user.Status == "" {
		user.Status = model.UserStatusActive
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func WarnDefaultSecurityConfig() {
	if config.Cfg.AdminUsername == "admin" && config.Cfg.AdminPassword == "mfncanvas" {
		log.Println("WARNING: using default admin credentials, please set ADMIN_USERNAME and ADMIN_PASSWORD to safer values before deployment")
	}
}

func safeRedirectPath(redirect string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, redirect)
	if !strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "//") || strings.HasPrefix(cleaned, "/\\") {
		return "/"
	}
	return cleaned
}