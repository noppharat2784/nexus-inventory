package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/noppharat2784/nexus-crud/internal/database"
	"github.com/noppharat2784/nexus-crud/internal/product"
	"github.com/noppharat2784/nexus-crud/internal/reservation"
	"github.com/noppharat2784/nexus-crud/internal/stockmovement"
	"github.com/noppharat2784/nexus-crud/internal/tenant"
)

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func newMux(db *pgxpool.Pool) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler(db.Ping))

	mux.HandleFunc("/api/products", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			products, err := product.List(r.Context(), db)
			if err != nil {
				log.Printf("list products: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data []product.ProductListItem `json:"data"`
			}{
				Data: products,
			})

		case http.MethodPost:
			var input product.CreateProductInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}

			input.SKU = strings.TrimSpace(input.SKU)
			input.ProductName = strings.TrimSpace(input.ProductName)

			if input.TenantID <= 0 {
				http.Error(w, "invalid tenant_id", http.StatusBadRequest)
				return
			}
			if message := productMetadataError(input.SKU, input.ProductName, input.Price); message != "" {
				http.Error(w, message, http.StatusBadRequest)
				return
			}
			if !validActualStock(input.ActualStock) {
				http.Error(w, "actual_stock must be between 0 and 2147483647", http.StatusBadRequest)
				return
			}

			createdProduct, err := product.Create(r.Context(), db, input)
			if err != nil {
				writeProductError(w, opCreateProduct, err)
				return
			}

			writeJSON(w, http.StatusCreated, struct {
				Data product.ProductListItem `json:"data"`
			}{
				Data: createdProduct,
			})

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/products/{id}", func(w http.ResponseWriter, r *http.Request) {
		productID, ok := parsePositiveID(r.PathValue("id"))
		if !ok {
			http.Error(w, "invalid product id", http.StatusBadRequest)
			return
		}

		switch r.Method {
		case http.MethodGet:
			p, err := product.GetByID(r.Context(), db, productID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					http.Error(w, "product not found", http.StatusNotFound)
					return
				}
				log.Printf("get product: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data product.ProductListItem `json:"data"`
			}{
				Data: p,
			})

		case http.MethodPut:
			var input product.UpdateProductInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}

			input.SKU = strings.TrimSpace(input.SKU)
			input.ProductName = strings.TrimSpace(input.ProductName)

			// Reject explicit null or out-of-range values for protected fields as malformed input.
			if input.TenantID.Set {
				if !input.TenantID.Valid || input.TenantID.Value <= 0 {
					http.Error(w, "invalid tenant_id", http.StatusBadRequest)
					return
				}
			}
			if input.ActualStock.Set {
				if !input.ActualStock.Valid || !validActualStock(input.ActualStock.Value) {
					http.Error(w, "invalid actual_stock", http.StatusBadRequest)
					return
				}
			}
			if message := productMetadataError(input.SKU, input.ProductName, input.Price); message != "" {
				http.Error(w, message, http.StatusBadRequest)
				return
			}

			updatedProduct, err := product.Update(r.Context(), db, productID, input)
			if err != nil {
				writeProductError(w, opUpdateProduct, err)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data product.ProductListItem `json:"data"`
			}{
				Data: updatedProduct,
			})

		case http.MethodDelete:
			if err := product.Delete(r.Context(), db, productID); err != nil {
				writeProductError(w, opDeleteProduct, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/tenants", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			tenants, err := tenant.List(r.Context(), db)
			if err != nil {
				log.Printf("list tenants: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data []tenant.TenantListItem `json:"data"`
			}{
				Data: tenants,
			})

		case http.MethodPost:
			var input tenant.CreateTenantInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}

			input.TenantName = strings.TrimSpace(input.TenantName)
			if message := tenantNameError(input.TenantName); message != "" {
				http.Error(w, message, http.StatusBadRequest)
				return
			}

			tenantID, err := tenant.Create(r.Context(), db, input)
			if err != nil {
				writeTenantError(w, opCreateTenant, err)
				return
			}

			writeJSON(w, http.StatusCreated, struct {
				Data tenant.TenantListItem `json:"data"`
			}{
				Data: tenant.TenantListItem{
					TenantID:   tenantID,
					TenantName: input.TenantName,
				},
			})

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/tenants/{id}", func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := parsePositiveID(r.PathValue("id"))
		if !ok {
			http.Error(w, "invalid tenant id", http.StatusBadRequest)
			return
		}

		switch r.Method {
		case http.MethodPut:
			var input tenant.UpdateTenantInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}

			input.TenantName = strings.TrimSpace(input.TenantName)
			if message := tenantNameError(input.TenantName); message != "" {
				http.Error(w, message, http.StatusBadRequest)
				return
			}

			if err := tenant.Update(r.Context(), db, tenantID, input); err != nil {
				writeTenantError(w, opUpdateTenant, err)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data tenant.TenantListItem `json:"data"`
			}{
				Data: tenant.TenantListItem{
					TenantID:   tenantID,
					TenantName: input.TenantName,
				},
			})

		case http.MethodDelete:
			if err := tenant.Delete(r.Context(), db, tenantID); err != nil {
				writeTenantError(w, opDeleteTenant, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/reservations", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			reservations, err := reservation.List(r.Context(), db)
			if err != nil {
				log.Printf("list reservations: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data []reservation.ReservationListItem `json:"data"`
			}{
				Data: reservations,
			})

		case http.MethodPost:
			var input reservation.CreateReservationInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}

			input.Status = strings.ToUpper(strings.TrimSpace(input.Status))

			if input.ProductID <= 0 {
				http.Error(w, "invalid product_id", http.StatusBadRequest)
				return
			}
			if input.ReservedQty <= 0 {
				http.Error(w, "reserved_qty must be > 0", http.StatusBadRequest)
				return
			}
			if input.Status == "" {
				http.Error(w, "reservation status is required", http.StatusBadRequest)
				return
			}
			if !reservation.IsValidStatus(input.Status) {
				http.Error(w, "invalid reservation status", http.StatusBadRequest)
				return
			}
			if err := reservation.ValidateCreateStatus(input.Status); err != nil {
				writeReservationError(w, opCreateReservation, err)
				return
			}

			createdReservation, err := reservation.Create(r.Context(), db, input)
			if err != nil {
				writeReservationError(w, opCreateReservation, err)
				return
			}

			writeJSON(w, http.StatusCreated, struct {
				Data reservation.ReservationListItem `json:"data"`
			}{
				Data: createdReservation,
			})

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/reservations/{id}", func(w http.ResponseWriter, r *http.Request) {
		reservationID, ok := parsePositiveID(r.PathValue("id"))
		if !ok {
			http.Error(w, "invalid reservation id", http.StatusBadRequest)
			return
		}

		switch r.Method {
		case http.MethodGet:
			item, err := reservation.GetByID(r.Context(), db, reservationID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					http.Error(w, "reservation not found", http.StatusNotFound)
					return
				}
				log.Printf("get reservation: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data reservation.ReservationListItem `json:"data"`
			}{
				Data: item,
			})

		case http.MethodPut:
			var input reservation.UpdateReservationInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}

			input.Status = strings.ToUpper(strings.TrimSpace(input.Status))

			if input.ProductID <= 0 {
				http.Error(w, "invalid product_id", http.StatusBadRequest)
				return
			}
			if input.ReservedQty <= 0 {
				http.Error(w, "reserved_qty must be > 0", http.StatusBadRequest)
				return
			}
			if input.Status == "" {
				http.Error(w, "reservation status is required", http.StatusBadRequest)
				return
			}
			if !reservation.IsValidStatus(input.Status) {
				http.Error(w, "invalid reservation status", http.StatusBadRequest)
				return
			}

			updatedReservation, err := reservation.Update(r.Context(), db, reservationID, input)
			if err != nil {
				writeReservationError(w, opUpdateReservation, err)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data reservation.ReservationListItem `json:"data"`
			}{
				Data: updatedReservation,
			})

		case http.MethodDelete:
			if err := reservation.Delete(r.Context(), db, reservationID); err != nil {
				writeReservationError(w, opDeleteReservation, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/stock-movements", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			movements, err := stockmovement.List(r.Context(), db)
			if err != nil {
				log.Printf("list stock movements: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, struct {
				Data []stockmovement.StockMovementListItem `json:"data"`
			}{
				Data: movements,
			})

		case http.MethodPost:
			var input stockmovement.CreateStockMovementInput
			if err := decodeJSONObject(r.Body, &input); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}

			input.MovementType = strings.ToUpper(strings.TrimSpace(input.MovementType))

			if input.ProductID <= 0 {
				http.Error(w, "product_id must be > 0", http.StatusBadRequest)
				return
			}
			if input.Quantity <= 0 {
				http.Error(w, "quantity must be > 0", http.StatusBadRequest)
				return
			}
			if input.MovementType != "IN" && input.MovementType != "OUT" {
				http.Error(w, "movement_type must be IN or OUT", http.StatusBadRequest)
				return
			}

			movement, err := stockmovement.Create(r.Context(), db, input)
			if err != nil {
				writeStockMovementError(w, opCreateStockMovement, err)
				return
			}

			writeJSON(w, http.StatusCreated, struct {
				Data stockmovement.StockMovementListItem `json:"data"`
			}{
				Data: movement,
			})

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	return mux
}

func main() {
	ctx := context.Background()

	db, err := database.Open(ctx)
	if err != nil {
		log.Fatal("database startup failed; check DATABASE_URL and PostgreSQL availability")
	}
	defer db.Close()

	log.Println("connected to PostgreSQL successfully")
	log.Println("server listening on http://localhost:8080")

	if err := http.ListenAndServe(":8080", newMux(db)); err != nil {
		log.Fatal(err)
	}
}
