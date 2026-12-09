package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"mfncanvas/config"
	"mfncanvas/model"
	"mfncanvas/repository"
	"mfncanvas/service"
)

func TestParameterTranslationChannelFlow(t *testing.T) {
	const marker = "PARAMETER_TRANSLATION_FLOW_CHILD"
	if os.Getenv(marker) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestParameterTranslationChannelFlow$", "-test.timeout=40s")
		cmd.Env = append(os.Environ(), marker+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated custom flow: %v\n%s", err, output)
		}
		return
	}
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:", AILogDir: t.TempDir()}
	blockProtocolNetwork(t)
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection, _ := db.DB()
	connection.SetMaxOpenConns(1)
	defer connection.Close()
	user := model.User{ID: "custom-user", Username: "custom-user", Role: model.UserRoleAdmin, Status: model.UserStatusActive, Credits: 10000}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repository.AddPoolAvailable(user.ID, model.CreditPoolGeneral, model.CreditsToMicro(10000), model.CreditLot{
		ID: "lot-test", Source: model.CreditLotSourceAdminAdjust, Pool: string(model.CreditPoolGeneral),
		AmountMicrocredits: model.CreditsToMicro(10000), RemainingMicrocredits: model.CreditsToMicro(10000),
		Amount: 10000, Remaining: 10000, CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.SaveLogicalModel(&model.LogicalModel{
		ModelKey: "custom-model", DisplayName: "custom-model", Capability: "video",
		PriceCurrency: model.PriceCurrencyCredits, BillingMode: model.BillingModeFixedRequest, Enabled: true,
		PriceTiers: []model.ModelPriceTier{{
			Name: "默认", BillingMode: model.BillingModeFixedRequest,
			UnitPriceMicrocredits: model.CreditsToMicro(2), PriceConfigured: true, Enabled: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"image", "audio", "video"} {
		t.Run(kind, func(t *testing.T) {
			source := `{models:{"custom-model":{POST:{url:"/custom",body:{text:prompt,model}},result:"output.url"}}}`
			if kind == "video" {
				source = `{poll:{taskId:"id",GET:{url:"/custom/{taskId}"},status:"state",success:["done"],failure:["failed"]},models:{"custom-model":{POST:{url:"/custom",body:{text:prompt,model}},result:"output.url"}}}`
			}
			channel := model.ModelChannel{ID: "custom-channel", Name: "custom", Protocol: "apimart", BaseURL: "https://upstream.invalid/v1", APIKey: "secret-key", Models: []string{"custom-model"}, Enabled: true, Weight: 1, ParameterTranslation: source}
			if _, err := repository.SaveSettings(model.Settings{Private: model.PrivateSetting{Channels: []model.ModelChannel{channel}}, Public: model.PublicSetting{ModelChannel: model.PublicModelChannelSetting{}}}, "fixture"); err != nil {
				t.Fatal(err)
			}
			public, err := service.PublicSettings()
			encoded, _ := json.Marshal(public)
			if err != nil || strings.Contains(string(encoded), source) || strings.Contains(string(encoded), channel.APIKey) || len(public.ModelChannel.Channels[0].ParameterTranslationModels) != 1 {
				t.Fatalf("public metadata leaked or missing: %s %v", encoded, err)
			}
			calls := 0
			protocolMockHTTP(t, func(request *http.Request) (*http.Response, error) {
				calls++
				path := "/v1/custom"
				payload := `{"output":{"url":"https://media.invalid/` + kind + `"}}`
				if kind == "video" {
					if calls == 1 {
						payload = `{"id":"job"}`
					} else {
						path += "/job"
						payload = `{"state":"done","output":{"url":"https://media.invalid/video"}}`
					}
				}
				if request.URL.Path != path || request.Header.Get("Authorization") != "Bearer secret-key" {
					t.Fatalf("custom route/auth: %s %v", request.URL, request.Header)
				}
				if calls == 1 {
					body, _ := io.ReadAll(request.Body)
					assertProtocolJSONValue(t, json.RawMessage(body), `{"model":"custom-model","text":"hello"}`)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})
			endpoint := map[string]string{"image": "/images/generations", "audio": "/audio/speech", "video": "/videos"}[kind]
			body := `{"model":"custom-model","seconds":5,"_parameterTranslation":{"kind":"` + kind + `","variables":{"prompt":"hello","seconds":5}}}`
			request := httptest.NewRequest("POST", endpoint, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Model-Channel-ID", channel.ID)
			request = request.WithContext(service.WithUser(request.Context(), model.PublicUser(user)))
			writer := httptest.NewRecorder()
			if kind == "video" {
				AIVideos(writer, request)
			} else {
				proxyAIRequest(writer, request, endpoint)
			}
			if writer.Code != 200 || strings.Contains(writer.Body.String(), `"code":1`) {
				t.Fatalf("response=%s", writer.Body)
			}
			if kind == "video" {
				var envelope struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				_ = json.Unmarshal(writer.Body.Bytes(), &envelope)
				task, found, err := repository.GetVideoTask(envelope.Data.ID)
				if err != nil || !found || task.ParameterTranslationSnapshot == "" || task.Credits != 10 || task.Seconds != "5" || task.BillingOrderID == "" {
					t.Fatalf("snapshot missing: %+v err=%v", task, err)
				}
				channel.ParameterTranslation = ""
				_, _ = repository.SaveSettings(model.Settings{Private: model.PrivateSetting{Channels: []model.ModelChannel{channel}}}, "changed")
				update, err := pollVideoTaskFromUpstream(context.Background(), task)
				if err != nil || update.VideoURL != "https://media.invalid/video" {
					t.Fatalf("snapshot poll=%+v err=%v", update, err)
				}
				if encoded, _ := json.Marshal(service.VideoTaskResponse(task)); strings.Contains(string(encoded), "source") && strings.Contains(string(encoded), "models") {
					t.Fatalf("private snapshot leaked: %s", encoded)
				}
				order, err := repository.GetBillingOrder(task.BillingOrderID)
				if err != nil || order == nil {
					t.Fatalf("billing order missing: %v", err)
				}
				if order.Status != model.BillingStatusSettled {
					if settleErr := service.SettleBillingOrder(order.ID, 0, nil, 5, 0); settleErr != nil {
						t.Fatalf("settle: %v", settleErr)
					}
					order, err = repository.GetBillingOrder(task.BillingOrderID)
					if err != nil || order == nil || order.Status != model.BillingStatusSettled {
						t.Fatalf("expected settled billing order, got %+v err=%v", order, err)
					}
				}
				failedOrder, reserveErr := service.ReserveBillingForModel(user.ID, "pt-fail-"+kind, "custom-model", "video", 5, "", nil, 0, 0)
				if reserveErr != nil {
					t.Fatal(reserveErr)
				}
				failedTask := model.VideoTask{
					ID: "pt-fail-task", UserID: user.ID, Model: "custom-model", Status: "running",
					BillingOrderID: failedOrder.ID, Credits: model.MicroToCredits(failedOrder.ReservedAmountMicrocredits),
					CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
				}
				if _, err := repository.SaveVideoTask(failedTask); err != nil {
					t.Fatal(err)
				}
				failed := service.VideoTaskPollUpdate{Status: "failed", Error: "provider rejected"}
				if err := service.UpdateVideoTaskFromPoll(failedTask, failed); err != nil {
					t.Fatal(err)
				}
				if err := service.UpdateVideoTaskFromPoll(failedTask, failed); err != nil {
					t.Fatal(err)
				}
				refunded, err := repository.GetBillingOrder(failedOrder.ID)
				if err != nil || refunded == nil || refunded.Status != model.BillingStatusRefunded {
					t.Fatalf("expected refunded order, got %+v err=%v", refunded, err)
				}
			} else if !strings.Contains(writer.Body.String(), "https://media.invalid/"+kind) {
				t.Fatalf("media result=%s", writer.Body)
			}
			if calls != map[string]int{"image": 1, "audio": 1, "video": 2}[kind] {
				t.Fatalf("unexpected resubmission: %d", calls)
			}
		})
	}
	t.Run("personal-channel", func(t *testing.T) {
		ctx := service.WithUser(context.Background(), model.PublicUser(user))
		raw := json.RawMessage(`{"localChannels":[{"id":"personal","protocol":"openai","baseUrl":"https://upstream.invalid/v1","apiKey":"personal-key","models":["personal-model"]}],"channelTranslations":[{"channelId":"personal","parameterTranslation":"{models:{'personal-model':{POST:{url:'/personal',body:{prompt}},result:'url'}}}"}]}`)
		if _, err := service.SaveCurrentUserModelConfig(ctx, raw); err != nil {
			t.Fatal(err)
		}
		protocolMockHTTP(t, func(r *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected personal channel upstream call: %s", r.URL)
			return nil, nil
		})
		r := httptest.NewRequest("POST", "/images/generations", strings.NewReader(`{"model":"personal-model","_parameterTranslation":{"kind":"image","variables":{"prompt":"personal prompt"}}}`)).WithContext(ctx)
		r.Header.Set("X-User-Model-Channel-ID", "personal")
		w := httptest.NewRecorder()
		proxyAIRequest(w, r, "/images/generations")
		body := w.Body.String()
		if !strings.Contains(body, service.MsgLocalChannelDenied) {
			t.Fatalf("personal response %s", body)
		}
		if _, err := service.SelectUserLocalModelChannelForModel(user.ID, "personal-model", "personal"); err == nil || !strings.Contains(err.Error(), service.MsgLocalChannelDenied) {
			t.Fatalf("select local channel: %v", err)
		}
	})
}
