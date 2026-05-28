package com.agex.trading.ui.portfolio

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.TrendingDown
import androidx.compose.material.icons.filled.TrendingUp
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.agex.trading.domain.model.Position
import com.agex.trading.ui.terminal.TerminalViewModel
import com.agex.trading.ui.theme.PanelBg
import com.agex.trading.ui.theme.TradingGreen
import com.agex.trading.ui.theme.TradingRed

@Composable
fun PortfolioScreen(
    viewModel: TerminalViewModel,
    modifier: Modifier = Modifier
) {
    val cashBalance by viewModel.cashBalance.collectAsState()
    val positions by viewModel.positions.collectAsState()

    // Calculate total unrealized PnL
    val totalUnrealizedPnL = positions.sumOf { it.unrealizedPnL }
    val totalPortfolioVal = positions.sumOf { it.quantity * it.averageEntryPrice } + totalUnrealizedPnL
    val totalEquity = cashBalance + totalPortfolioVal
    
    val isPositive = totalUnrealizedPnL >= 0
    val pnlColor = if (isPositive) TradingGreen else TradingRed

    LazyColumn(
        modifier = modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp)
    ) {
        // NAV Summary Card
        item {
            Card(
                colors = CardDefaults.cardColors(containerColor = PanelBg),
                shape = RoundedCornerShape(16.dp),
                modifier = Modifier.fillMaxWidth()
            ) {
                Column(modifier = Modifier.padding(20.dp)) {
                    Text(
                        text = "Net Asset Value (Equity)",
                        fontSize = 11.sp,
                        fontWeight = FontWeight.Bold,
                        color = Color.Gray,
                        modifier = Modifier.padding(bottom = 4.dp)
                    )
                    Text(
                        text = "$${String.format("%,.2f", totalEquity)}",
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Black,
                        fontFamily = FontFamily.Monospace,
                        color = Color.White
                    )

                    Spacer(modifier = Modifier.height(16.dp))

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Column {
                            Text("Available Cash", fontSize = 10.sp, color = Color.Gray)
                            Text(
                                text = "$${String.format("%,.2f", cashBalance)}",
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Monospace,
                                color = Color.White
                            )
                        }

                        Column(horizontalAlignment = Alignment.End) {
                            Text("Unrealized P&L", fontSize = 10.sp, color = Color.Gray)
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp)
                            ) {
                                Icon(
                                    imageVector = if (isPositive) Icons.Default.TrendingUp else Icons.Default.TrendingDown,
                                    contentDescription = null,
                                    tint = pnlColor,
                                    modifier = Modifier.size(14.dp)
                                )
                                Text(
                                    text = "$${String.format("%,.2f", totalUnrealizedPnL)}",
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.Bold,
                                    fontFamily = FontFamily.Monospace,
                                    color = pnlColor
                                )
                            }
                        }
                    }
                }
            }
        }

        // Section Title: Open Positions
        item {
            Text(
                text = "Open Positions (${positions.size})",
                fontSize = 12.sp,
                fontWeight = FontWeight.Bold,
                color = Color.Gray,
                modifier = Modifier.padding(top = 8.dp)
            )
        }

        // Positions List
        if (positions.isEmpty()) {
            item {
                Card(
                    colors = CardDefaults.cardColors(containerColor = PanelBg),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp)
                ) {
                    Box(
                        modifier = Modifier.fillMaxWidth().padding(32.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = "No open stock positions. Open Terminal tab to trade.",
                            fontSize = 12.sp,
                            color = Color.Gray
                        )
                    }
                }
            }
        } else {
            items(positions) { pos ->
                PositionRowWidget(pos)
            }
        }
    }
}

@Composable
fun PositionRowWidget(pos: Position) {
    val posValue = pos.quantity * pos.averageEntryPrice + pos.unrealizedPnL
    val isPositive = pos.unrealizedPnL >= 0
    val pnlColor = if (isPositive) TradingGreen else TradingRed

    Card(
        colors = CardDefaults.cardColors(containerColor = PanelBg),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxWidth()
    ) {
        Row(
            modifier = Modifier.padding(16.dp).fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column {
                Text(
                    text = pos.symbol,
                    fontWeight = FontWeight.Bold,
                    fontSize = 15.sp,
                    color = Color.White
                )
                Text(
                    text = "${pos.quantity.toInt()} Shares @ $${String.format("%.2f", pos.averageEntryPrice)}",
                    fontSize = 12.sp,
                    color = Color.Gray
                )
            }

            Column(horizontalAlignment = Alignment.End) {
                Text(
                    text = "$${String.format("%.2f", posValue)}",
                    fontWeight = FontWeight.Bold,
                    fontSize = 14.sp,
                    fontFamily = FontFamily.Monospace,
                    color = Color.White
                )
                Text(
                    text = "${if (isPositive) "+" else ""}$${String.format("%.2f", pos.unrealizedPnL)}",
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                    color = pnlColor
                )
            }
        }
    }
}
