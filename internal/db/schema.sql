-- Create Users Table
CREATE TABLE IF NOT EXISTS users (
    id BIGSERIAL PRIMARY KEY,
    username VARCHAR(50) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    balance_cents BIGINT NOT NULL DEFAULT 1000000,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Create Orders Table
CREATE TABLE IF NOT EXISTS orders (
    id VARCHAR(50) PRIMARY KEY,
    user_id BIGINT REFERENCES users(id),
    symbol VARCHAR(10) NOT NULL,
    side VARCHAR(10) NOT NULL, -- BUY, SELL
    type VARCHAR(10) NOT NULL, -- LIMIT, MARKET, STOP
    price_cents BIGINT,
    quantity BIGINT NOT NULL,
    filled_quantity BIGINT DEFAULT 0,
    stop_price_cents BIGINT,
    status VARCHAR(20) NOT NULL, -- PENDING, PARTIALLY_FILLED, FILLED, CANCELLED, REJECTED
    created_at TIMESTAMP WITH TIME ZONE NOT NULL
);

-- Create Trades Table
CREATE TABLE IF NOT EXISTS trades (
    id VARCHAR(50) PRIMARY KEY,
    buyer_id BIGINT REFERENCES users(id),
    seller_id BIGINT REFERENCES users(id),
    symbol VARCHAR(10) NOT NULL,
    price_cents BIGINT NOT NULL,
    quantity BIGINT NOT NULL,
    buyer_order_id VARCHAR(50) REFERENCES orders(id),
    seller_order_id VARCHAR(50) REFERENCES orders(id),
    executed_at TIMESTAMP WITH TIME ZONE NOT NULL
);

-- Create Positions Table
CREATE TABLE IF NOT EXISTS positions (
    user_id BIGINT REFERENCES users(id),
    symbol VARCHAR(10) NOT NULL,
    quantity BIGINT NOT NULL DEFAULT 0,
    cost_basis_cents BIGINT NOT NULL DEFAULT 0,
    realized_pnl_cents BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, symbol)
);

-- Create Candlesticks Table
CREATE TABLE IF NOT EXISTS candlesticks (
    symbol VARCHAR(10) NOT NULL,
    timestamp TIMESTAMP WITH TIME ZONE NOT NULL,
    open_cents BIGINT NOT NULL,
    high_cents BIGINT NOT NULL,
    low_cents BIGINT NOT NULL,
    close_cents BIGINT NOT NULL,
    volume BIGINT NOT NULL,
    PRIMARY KEY (symbol, timestamp)
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_orders_user_id ON orders(user_id);
CREATE INDEX IF NOT EXISTS idx_orders_symbol_status ON orders(symbol, status);
CREATE INDEX IF NOT EXISTS idx_trades_buyer_id ON trades(buyer_id);
CREATE INDEX IF NOT EXISTS idx_trades_seller_id ON trades(seller_id);
CREATE INDEX IF NOT EXISTS idx_trades_symbol_executed ON trades(symbol, executed_at DESC);
CREATE INDEX IF NOT EXISTS idx_positions_user_id ON positions(user_id);
CREATE INDEX IF NOT EXISTS idx_candlesticks_symbol_timestamp ON candlesticks(symbol, timestamp DESC);
